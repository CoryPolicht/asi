// Package productownerreport exposes the single read-only Product Owner
// automation operation. It emits deterministic state and drift evidence only.
// It never renders generated sections, changes statuses, archives reports, or
// accepts a force flag.
package productownerreport

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/corypolicht/asi/internal/skillrun"
	"github.com/corypolicht/asi/internal/skillrun/product-owner/sections"
)

func init() {
	skillrun.Register("product-owner-report", "report", Handle)
}

// Handle is the skillrun entry point: parses args, calls sections.BuildReportInput,
// and writes JSON to the provided stdout writer. Always read-only.
func Handle(args []string, _ io.Reader, stdout io.Writer) error {
	vaultRoot, umbrella, _, err := ParseArgs(args)
	if err != nil {
		return err
	}

	reportInput, err := sections.BuildReportInput(vaultRoot, umbrella)
	if err != nil {
		return err
	}

	// Add metadata
	reportInput["timestamp"] = time.Now().UTC().Format(time.RFC3339)

	output, err := json.MarshalIndent(reportInput, "", "  ")
	if err != nil {
		return fmt.Errorf("serialize report: %w", err)
	}

	_, _ = fmt.Fprintln(stdout, string(output))
	return nil
}

// ParseArgs extracts --vault-root, --umbrella, and --format from args.
// Rejects unsafe flags (--force, --render, --script) as a security boundary.
func ParseArgs(args []string) (vaultRoot, umbrella, format string, err error) {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--vault-root":
			if i+1 >= len(args) {
				return "", "", "", fmt.Errorf("--vault-root requires a value")
			}
			vaultRoot = args[i+1]
			i++
		case "--umbrella":
			if i+1 >= len(args) {
				return "", "", "", fmt.Errorf("--umbrella requires a value")
			}
			umbrella = args[i+1]
			i++
		case "--format":
			if i+1 >= len(args) {
				return "", "", "", fmt.Errorf("--format requires a value")
			}
			format = args[i+1]
			i++
		case "--force", "--render", "--script":
			return "", "", "", fmt.Errorf("unsafe flag %s rejected — product-owner-report is always read-only", args[i])
		default:
			return "", "", "", fmt.Errorf("unknown argument: %s", args[i])
		}
	}

	if vaultRoot == "" {
		return "", "", "", fmt.Errorf("--vault-root is required")
	}
	if umbrella == "" {
		return "", "", "", fmt.Errorf("--umbrella is required")
	}

	return vaultRoot, umbrella, format, nil
}
