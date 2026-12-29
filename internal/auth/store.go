package auth

import (
	"alexanderthegreat96/ubi-go/internal/upstream"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// fileStamp identifies one version of the session file without reading it.
type fileStamp struct {
	modTime time.Time
	size    int64
}

// statSessionFile returns the zero stamp when there is no session file.
func statSessionFile() (fileStamp, error) {
	info, err := os.Stat(userCachePath)
	if errors.Is(err, fs.ErrNotExist) {
		return fileStamp{}, nil
	}
	if err != nil {
		return fileStamp{}, err
	}
	return fileStamp{modTime: info.ModTime(), size: info.Size()}, nil
}

// saveUserData stores the session in the cache and always in the file as well:
// the cache may only be holding it in memory, and the file survives a restart.
func (a *Auth) saveUserData(ctx context.Context, data *UserData) error {
	a.cacheUserData(ctx, data)

	// Holding stateMu keeps adoptImported from mistaking this write for an import.
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	stamp, err := writeSessionFile(data)
	if err != nil {
		return err
	}
	a.fileSeen, a.fileKnown = stamp, true
	return nil
}

// persist saves a session that is already in use. Failing to store it doesn't
// make it unusable, so the error is only logged.
func (a *Auth) persist(ctx context.Context, data *UserData) {
	if err := a.saveUserData(ctx, data); err != nil {
		a.logger.Printf("Warning: session works but could not be saved to %s: %v", userCachePath, err)
	}
}

func (a *Auth) cacheUserData(ctx context.Context, data *UserData) {
	if a.cache == nil {
		return
	}
	jsonData, err := json.Marshal(data)
	if err != nil {
		return
	}
	if _, err := a.cache.Put(ctx, ubisoftAccountCacheKey, string(jsonData), a.storageTTLSeconds(data)); err != nil {
		a.logger.Printf("Could not cache the session: %v", err)
	}
}

// writeSessionFile writes to a temporary file and renames it, so a reader in
// another process never sees half a session. os.CreateTemp uses mode 0600.
func writeSessionFile(data *UserData) (fileStamp, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return fileStamp{}, fmt.Errorf("encoding session: %w", err)
	}

	dir := filepath.Dir(userCachePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fileStamp{}, fmt.Errorf("creating %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".ubisoft-user-*.tmp")
	if err != nil {
		return fileStamp{}, fmt.Errorf("writing session: %w", err)
	}
	defer os.Remove(tmp.Name())

	_, err = tmp.Write(raw)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fileStamp{}, fmt.Errorf("writing session: %w", err)
	}

	// Taken before the rename: afterwards the path may already be a newer import.
	info, err := os.Stat(tmp.Name())
	if err != nil {
		return fileStamp{}, fmt.Errorf("writing session: %w", err)
	}
	if err := os.Rename(tmp.Name(), userCachePath); err != nil {
		return fileStamp{}, fmt.Errorf("writing session: %w", err)
	}
	return fileStamp{modTime: info.ModTime(), size: info.Size()}, nil
}

func readSessionFile() (*UserData, error) {
	data, err := os.ReadFile(userCachePath)
	if err != nil {
		return nil, err
	}

	var user UserData
	if err := json.Unmarshal(data, &user); err != nil {
		return nil, fmt.Errorf("%s is not a valid session file", userCachePath)
	}
	return &user, nil
}

// storedSessions returns the stored sessions, latest expiry first, so a stale
// copy never wins. They may be expired: the rememberMeTicket still has its use.
func (a *Auth) storedSessions(ctx context.Context) []UserData {
	var stored []UserData

	// The stamp comes first, so an import landing after it is still noticed.
	stamp, statErr := statSessionFile()
	file, err := readSessionFile()
	if err == nil {
		stored = append(stored, *file)
	} else if !errors.Is(err, fs.ErrNotExist) {
		a.logger.Printf("Could not read the saved session: %v", err)
	}
	if statErr == nil {
		a.stateMu.Lock()
		a.fileSeen, a.fileKnown = stamp, true
		a.stateMu.Unlock()
	}

	if a.cache != nil {
		if val, err := a.cache.Get(ctx, ubisoftAccountCacheKey); err == nil && val.Data != "" {
			var cached UserData
			if json.Unmarshal([]byte(val.Data), &cached) == nil {
				if len(stored) == 1 && expiryOf(&cached).After(expiryOf(&stored[0])) {
					return []UserData{cached, stored[0]}
				}
				stored = append(stored, cached)
			}
		}
	}
	return stored
}

// loadUserData returns the stored session with the latest expiry.
func (a *Auth) loadUserData(ctx context.Context) (*UserData, error) {
	stored := a.storedSessions(ctx)
	if len(stored) == 0 {
		return nil, fs.ErrNotExist
	}
	return &stored[0], nil
}

// adoptImported picks up a session that another process, normally
// "ubi-go session import", wrote to the session file. When nothing changed it
// costs one stat, so it can run on every request, even while backing off.
func (a *Auth) adoptImported(ctx context.Context, rejectedTicket string) {
	imported := a.checkSessionFile(rejectedTicket)
	if imported != nil {
		// Otherwise an older session with a later expiry could win after a restart.
		a.cacheUserData(ctx, imported)
	}
}

func (a *Auth) checkSessionFile(rejectedTicket string) *UserData {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()

	// Before the first load there is nothing to compare with.
	if !a.fileKnown {
		return nil
	}
	stamp, err := statSessionFile()
	if err != nil || stamp == a.fileSeen {
		return nil
	}
	if stamp == (fileStamp{}) {
		a.fileSeen = stamp
		return nil
	}
	user, err := readSessionFile()
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return nil // possibly being replaced right now; look again next time
	}
	renewable := err == nil && !a.usable(rejectedTicket) && user.RememberMeTicket != "" && !a.refused[user.RememberMeTicket]
	if renewable && a.isExpired(user) && a.run != nil {
		return nil // the running login may have missed it; look again afterwards
	}
	a.fileSeen = stamp
	if err != nil {
		a.logger.Printf("Ignoring the changed session file: %v", err)
		return nil
	}

	current := a.session()
	if !a.isExpired(user) {
		if user.Ticket == current.Ticket || user.Ticket == rejectedTicket {
			return nil
		}
		a.setSession(*user)
		a.login.reset()
		a.renew.reset()
		a.logger.Printf("Using the session imported into %s (expires %s)", userCachePath, user.Expiration)
		return user
	}
	if renewable {
		// It can still be exchanged for a new session, so don't wait for the backoff.
		a.login.reset()
		a.logger.Println("Imported session is expired but renewable, trying it now")
	}
	return nil
}

// parseSession validates a response of POST /v3/profiles/sessions. Its errors
// never quote the input, which holds tickets.
func parseSession(body []byte) (*UserData, error) {
	var resp struct {
		UserData
		URL string `json:"url"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, errors.New("unreadable session response: not the expected JSON")
	}
	if resp.Ticket == "" && resp.URL != "" {
		return nil, &upstream.UnavailableError{Reason: upstream.ReasonChallenged, Err: errors.New("got a captcha challenge instead of a session")}
	}
	if resp.Ticket == "" {
		return nil, errors.New("session response has no ticket")
	}
	return &resp.UserData, nil
}
