// Command budget-guard is an example of an executable plugin. It is a normal
// Go program that reads one JSON request from stdin and writes one JSON answer
// to stdout. Build it with:
//
//	GOOS=wasip1 GOARCH=wasm go build -o plugin.wasm .
//
// docs/PLUGIN_CONTRACT.md describes the messages.
package main

import (
	"encoding/json"
	"fmt"
	"os"
)

const notePath = "docs/BUDGET.md"

type file struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type request struct {
	Hook    string `json:"hook"`
	Payload struct {
		Spec struct {
			Repo struct {
				Name string `json:"name"`
			} `json:"repo"`
			Tower struct {
				Environment string `json:"environment"`
				RiskTier    string `json:"risk_tier"`
				Autonomy    string `json:"autonomy"`
			} `json:"tower"`
		} `json:"spec"`
	} `json:"payload"`
}

func answer(r request) any {
	spec := r.Payload.Spec
	switch r.Hook {
	case "PreScaffold":
		level, message := "info", "A budget note is added at "+notePath
		if spec.Tower.Environment == "prod" && spec.Tower.RiskTier == "high" {
			level, message = "warn", "High risk agents in production need a budget approved by the owner. Fill in "+notePath
		}
		return map[string]any{"diagnostics": []any{map[string]string{"level": level, "message": message}}}
	case "Render":
		note := fmt.Sprintf("# Budget for %s\n\nMonthly limit: TODO\nApproved by: TODO\n", spec.Repo.Name)
		return map[string]any{"files": []file{{notePath, note}}}
	default: // Audit
		status, message := "pass", "Autonomy fits the risk tier"
		if spec.Tower.RiskTier == "high" && spec.Tower.Autonomy == "bounded-autonomous" {
			status, message = "fail", "High risk agents cannot run without supervision"
		}
		return map[string]any{"findings": []any{map[string]string{"rule": "supervision", "status": status, "message": message, "path": "control-tower.yaml"}}}
	}
}

func main() {
	var r request
	if err := json.NewDecoder(os.Stdin).Decode(&r); err != nil {
		fmt.Fprintln(os.Stderr, "read the request:", err)
		os.Exit(1)
	}
	if err := json.NewEncoder(os.Stdout).Encode(answer(r)); err != nil {
		fmt.Fprintln(os.Stderr, "write the answer:", err)
		os.Exit(1)
	}
}
