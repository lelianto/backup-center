package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/lelianto/dbraft/internal/adapters"
	"github.com/lelianto/dbraft/internal/ecosystem"
	"github.com/lelianto/dbraft/internal/plan1"
	"github.com/lelianto/dbraft/internal/portability"
	"github.com/lelianto/dbraft/pkg/odrs"
)

func isRoadmapCommand(mode string) bool {
	switch mode {
	case "adapters", "scope", "migrate-check", "iac", "odrs-spec", "mcp-check":
		return true
	}
	return false
}

func runRoadmapCommand(mode string, args []string, out io.Writer) error {
	switch mode {
	case "adapters":
		return json.NewEncoder(out).Encode(adapters.DefaultRegistry().Names())
	case "scope":
		return json.NewEncoder(out).Encode(plan1.DefaultScopeMatrix())
	case "migrate-check":
		fs := flag.NewFlagSet("migrate-check", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		src := fs.String("source", "supabase", "source provider")
		dst := fs.String("target", "neon", "target provider")
		srcVer := fs.Int("source-version", 16, "source major version")
		dstVer := fs.Int("target-version", 16, "target major version")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if err := plan1.ValidateCompatibleMigration(*src, *dst); err != nil {
			return err
		}
		rep, err := portability.EvaluateMigration(context.Background(), portability.MigrationPlan{
			Source: portability.Endpoint{Provider: *src, Engine: "postgresql", MajorVersion: *srcVer, HasSuperuserRoles: true},
			Target: portability.Endpoint{Provider: *dst, Engine: "postgresql", MajorVersion: *dstVer},
			DryRun: true,
		})
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(rep)
	case "iac":
		fs := flag.NewFlagSet("iac", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		format := fs.String("format", "terraform", "terraform, k8s, or github-actions")
		name := fs.String("name", "", "policy name")
		engine := fs.String("engine", "postgres", "database engine")
		dest := fs.String("destination", "", "remote destination")
		schedule := fs.String("schedule", "0 2 * * *", "cron schedule")
		retention := fs.Int("retention", 30, "retention days")
		if err := fs.Parse(args); err != nil {
			return err
		}
		spec := ecosystem.PolicySpec{
			Name:        *name,
			Engine:      *engine,
			Schedule:    *schedule,
			Destination: *dest,
			Retention:   *retention,
		}
		var rendered string
		var err error
		switch *format {
		case "terraform":
			rendered, err = ecosystem.RenderTerraform(spec)
		case "k8s":
			rendered, err = ecosystem.RenderKubernetesCRD(spec)
		case "github-actions":
			rendered, err = ecosystem.RenderGitHubAction(spec)
		default:
			return fmt.Errorf("unsupported iac format %q", *format)
		}
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, rendered)
		return err
	case "odrs-spec":
		return json.NewEncoder(out).Encode(map[string]any{
			"specVersion": odrs.SpecVersion,
			"name":        "Open Data Resilience Standard",
			"encrypted":   true,
			"signature":   "HMAC-SHA256",
		})
	case "mcp-check":
		srv := ecosystem.NewMCPServer(ecosystem.MCPConfig{AllowedScopes: []string{"read", "backup"}})
		resp := srv.HandleJSONRPC(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		_, err := out.Write(append(resp, '\n'))
		return err
	default:
		return errors.New("unknown roadmap command")
	}
}
