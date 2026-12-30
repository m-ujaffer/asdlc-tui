package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
)

// checkFilesCmd parses YAML and JSON. The pre-commit hook of languages without
// their own YAML parser calls it.
func (a *App) checkFilesCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "check-files <file>...",
		Short:  "Check that YAML and JSON files can be parsed",
		Hidden: true,
		RunE: func(_ *cobra.Command, args []string) error {
			var problems []error
			for _, name := range args {
				if err := checkFile(name); err != nil {
					problems = append(problems, fmt.Errorf("%s: %w", name, err))
				}
			}
			return errors.Join(problems...)
		},
	}
}

func checkFile(name string) error {
	switch filepath.Ext(name) {
	case ".yaml", ".yml", ".json":
	default:
		return nil
	}
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	// JSON is a subset of YAML, and a file may hold several documents.
	dec := yaml.NewDecoder(f)
	for {
		var node yaml.Node
		if err := dec.Decode(&node); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
	}
}
