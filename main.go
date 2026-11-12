// Command leetbub is a terminal UI for solving LeetCode problems.
package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/jhaton/leetbub/internal/config"
	"github.com/jhaton/leetbub/internal/ui"
)

func main() {
	paths := config.DefaultPaths()
	cfg, err := config.Load(paths)
	if err != nil {
		fmt.Fprintf(os.Stderr, "leetbub: config %s: %v\n", paths.ConfigFile, err)
		os.Exit(1)
	}
	if _, err := tea.NewProgram(ui.New(cfg, paths)).Run(); err != nil {
		fmt.Fprintf(os.Stderr, "leetbub: %v\n", err)
		os.Exit(1)
	}
}
