// The test plugin. The description in the spec, or the imported text, picks
// how it behaves.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type envelope struct {
	Hook    string `json:"hook"`
	Payload struct {
		Content string `json:"content"`
		Spec    struct {
			Repo struct {
				Description string `json:"description"`
			} `json:"repo"`
		} `json:"spec"`
		Paths []string `json:"paths"`
		Files []any    `json:"files"`
	} `json:"payload"`
}

func main() {
	var e envelope
	if err := json.NewDecoder(os.Stdin).Decode(&e); err != nil {
		panic(err)
	}
	mode := e.Payload.Spec.Repo.Description + e.Payload.Content
	switch {
	case strings.Contains(mode, e.Hook+"-crash"):
		fmt.Fprintln(os.Stderr, "it broke")
		os.Exit(3)
	case strings.Contains(mode, e.Hook+"-garbage"):
		fmt.Println("not json")
		return
	case strings.Contains(mode, e.Hook+"-loop"):
		for { //nolint:revive // it must never end
		}
	case strings.Contains(mode, e.Hook+"-flood"):
		block := strings.Repeat("x", 1<<20)
		for range 65 {
			if _, err := fmt.Print(block); err != nil {
				fmt.Fprintln(os.Stderr, "write refused")
				os.Exit(4)
			}
		}
	}
	level, status, path := "info", "pass", "docs/from-plugin.md"
	if strings.Contains(mode, "deny") {
		level = "error"
	}
	if strings.Contains(mode, "odd-status") {
		status = "maybe"
	}
	if strings.Contains(mode, "escape") {
		path = "../outside.md"
	}
	if strings.Contains(mode, "takeover") {
		path = "CLAUDE.md"
	}
	diagnostics := map[string]any{"diagnostics": []any{map[string]string{"level": level, "message": e.Hook + " ran"}}}
	answers := map[string]any{
		"ImportModel": map[string]any{"model": map[string]any{
			"api_version": "asdlc.dev/v1", "kind": "SystemModel", "id": "from-plugin", "version": "1.0.0",
			"components": []any{map[string]string{"id": "Thing", "name": "thing"}},
		}},
		"PreScaffold":  diagnostics,
		"PostScaffold": diagnostics,
		"Render":       map[string]any{"files": []any{map[string]string{"path": path, "content": fmt.Sprintln(len(e.Payload.Paths) > 0)}}},
		"Audit": map[string]any{"findings": []any{map[string]string{
			"rule": "seen", "status": status, "message": fmt.Sprintf("%d files", len(e.Payload.Files)),
		}}},
	}
	if err := json.NewEncoder(os.Stdout).Encode(answers[e.Hook]); err != nil {
		panic(err)
	}
}
