package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/common-creation/backlog-tui/internal/config"
	"github.com/common-creation/backlog-tui/internal/ui"
)

func main() {
	profile := flag.String("profile", "", "profile name from ~/.backlog/credentials")
	open := flag.String("open", "", "issue key to open directly (requires --profile)")
	flag.Parse()

	if *open != "" && *profile == "" {
		fmt.Fprintln(os.Stderr, "Error: --open requires --profile")
		os.Exit(1)
	}

	creds, err := config.LoadCredentials()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	if len(creds.Profiles) == 0 {
		fmt.Fprintln(os.Stderr, "No profiles found in ~/.backlog/credentials")
		os.Exit(1)
	}

	if *profile != "" {
		if _, ok := creds.GetProfile(*profile); !ok {
			fmt.Fprintf(os.Stderr, "Profile %q not found in ~/.backlog/credentials\n", *profile)
			os.Exit(1)
		}
	}

	m := ui.NewApp(creds, *profile, *open)
	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
