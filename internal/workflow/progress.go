package workflow

import (
	"fmt"
	"os"
)

// Stage emits a fixed stage identifier for a local dashboard process.
func Stage(stage string) {
	if os.Getenv("DBRAFT_WORKFLOW_PROGRESS") == "1" {
		fmt.Fprintf(os.Stderr, "DBRAFT_STAGE %s\n", stage)
	}
}
