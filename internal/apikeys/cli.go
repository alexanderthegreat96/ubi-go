package apikeys

import (
	"fmt"
	"io"
	"text/tabwriter"
)

const usage = `Usage:
  ubi-go api-key add NAME     - Create a key and print it
  ubi-go api-key remove NAME  - Delete a key
  ubi-go api-key list         - Show every key
`

// RunCLI handles the arguments after "ubi-go api-key" and returns the process
// exit code.
func RunCLI(args []string, store *Store, stdout, stderr io.Writer) int {
	var err error
	switch {
	case len(args) == 2 && args[0] == "add":
		var created APIKey
		if created, err = store.Add(args[1]); err == nil {
			fmt.Fprintf(stdout, "Created API key %q:\n%s\n", created.Name, created.Key)
		}
	case len(args) == 2 && args[0] == "remove":
		if err = store.Remove(args[1]); err == nil {
			fmt.Fprintf(stdout, "Removed API key %q\n", args[1])
		}
	case len(args) == 1 && args[0] == "list":
		var keys []APIKey
		if keys, err = store.List(); err == nil {
			printKeys(stdout, keys)
		}
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}

	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}

func printKeys(w io.Writer, keys []APIKey) {
	if len(keys) == 0 {
		fmt.Fprintln(w, "No API keys found")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tKEY")
	for _, k := range keys {
		fmt.Fprintf(tw, "%s\t%s\n", k.Name, k.Key)
	}
	tw.Flush()
}
