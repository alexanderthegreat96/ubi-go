package auth

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"
)

const cliUsage = `Usage:
  ubi-go session import [FILE]  - Use a session from your own browser login
  ubi-go session status         - Show the saved session

To get FILE: open the network tab of your browser's developer tools, sign in at
https://connect.ubisoft.com with "Remember me" ticked, and save the JSON response
of the POST request to /v3/profiles/sessions. Without FILE, or with "-", it is
read from standard input. Treat it like a password and delete it afterwards.
`

// maxImportSize is far above any real session response.
const maxImportSize = 1 << 20

// RunCLI handles the arguments after "ubi-go session" and returns the process
// exit code. It never contacts Ubisoft and never prints tickets.
func RunCLI(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var err error
	switch {
	case (len(args) == 1 || len(args) == 2) && args[0] == "import":
		path := "-"
		if len(args) == 2 {
			path = args[1]
		}
		var user *UserData
		if user, err = importSession(path, stdin); err == nil {
			fmt.Fprintln(stdout, "Session imported. A running server picks it up within a minute.")
			printSession(stdout, user)
		}
	case len(args) == 1 && args[0] == "status":
		var user *UserData
		user, err = readSessionFile()
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintln(stdout, "No saved session found")
			return 0
		}
		if err == nil {
			printSession(stdout, user)
		}
	default:
		fmt.Fprint(stderr, cliUsage)
		return 2
	}

	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}

func importSession(path string, stdin io.Reader) (*UserData, error) {
	in := stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		in = f
	}

	raw, err := io.ReadAll(io.LimitReader(in, maxImportSize+1))
	if err != nil {
		return nil, fmt.Errorf("reading session: %w", err)
	}
	if len(raw) > maxImportSize {
		return nil, errors.New("input is too large to be a session response")
	}

	// Windows tools like to save text files with a byte order mark.
	user, err := parseSession(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	if err != nil {
		return nil, err
	}
	if user.SessionId == "" {
		return nil, errors.New("session response has no sessionId")
	}
	if expiryOf(user).IsZero() {
		return nil, errors.New("session response has no valid expiration")
	}
	if sessionExpired(user) && user.RememberMeTicket == "" {
		return nil, errors.New("this session has expired and has no rememberMeTicket to renew it; sign in again")
	}
	if _, err := writeSessionFile(user); err != nil {
		return nil, err
	}
	return user, nil
}

func printSession(w io.Writer, user *UserData) {
	state, remember := "valid", "yes"
	if sessionExpired(user) {
		state = "expired"
	}
	if user.RememberMeTicket == "" {
		remember = "no (the session can't be renewed automatically)"
	}
	expires := "unknown"
	if expiry := expiryOf(user); !expiry.IsZero() {
		expires = fmt.Sprintf("%s (%v)", expiry.UTC().Format(time.RFC3339), time.Until(expiry).Round(time.Minute))
	}
	fmt.Fprintf(w, "Session:          %s\nExpires:          %s\nrememberMeTicket: %s\n", state, expires, remember)
}
