package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/ancalabrese/ws1cli/internal/api"
	"github.com/ancalabrese/ws1cli/internal/auth"
	"github.com/ancalabrese/ws1cli/internal/config"
	"github.com/ancalabrese/ws1cli/internal/output"
	"github.com/spf13/cobra"
)

var groupDescriptions = map[string]string{
	"mam":    "Workspace ONE UEM MAM (Mobile Application Management) API",
	"mcm":    "Workspace ONE UEM MCM (Mobile Content Management) API",
	"mdm":    "Workspace ONE UEM MDM (Mobile Device Management) API",
	"mem":    "Workspace ONE UEM MEM (Mobile Email Management) API",
	"system": "Workspace ONE UEM System API",
}

func registerOperations(root *cobra.Command, app *appContext, ops []api.Operation) {
	groups := make(map[string]*cobra.Command)
	subgroups := make(map[string]*cobra.Command)

	sorted := make([]api.Operation, len(ops))
	copy(sorted, ops)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Group != sorted[j].Group {
			return sorted[i].Group < sorted[j].Group
		}
		if sorted[i].Subgroup != sorted[j].Subgroup {
			return sorted[i].Subgroup < sorted[j].Subgroup
		}
		return sorted[i].Use < sorted[j].Use
	})

	for _, op := range sorted {
		groupCmd, ok := groups[op.Group]
		if !ok {
			short := groupDescriptions[op.Group]
			if short == "" {
				short = fmt.Sprintf("Workspace ONE %s API", strings.ToUpper(op.Group))
			}
			groupCmd = &cobra.Command{
				Use:   op.Group,
				Short: short,
			}
			groups[op.Group] = groupCmd
			root.AddCommand(groupCmd)
		}

		parent := groupCmd
		if op.Subgroup != "" {
			subKey := op.Group + "/" + op.Subgroup
			subCmd, ok := subgroups[subKey]
			if !ok {
				subCmd = &cobra.Command{
					Use:   op.Subgroup,
					Short: fmt.Sprintf("%s %s endpoints", strings.ToUpper(op.Group), op.Subgroup),
				}
				subgroups[subKey] = subCmd
				groupCmd.AddCommand(subCmd)
			}
			parent = subCmd
		}

		parent.AddCommand(newOperationCmd(app, op))
	}
}

func newOperationCmd(app *appContext, op api.Operation) *cobra.Command {
	type boundParam struct {
		spec   api.ParamSpec
		strVal *string
		intVal *int
		fltVal *float64
		blVal  *bool
	}

	bound := make([]boundParam, len(op.Params))
	var (
		bodySpec            string
		acceptOverride      string
		contentTypeOverride string
		dryRun              bool
	)

	cmd := &cobra.Command{
		Use:   op.Use,
		Short: op.Short,
		RunE: func(cmd *cobra.Command, args []string) error {
			var (
				client *api.Client
				cfg    config.Config
				err    error
			)
			if dryRun {
				client, cfg, err = app.dryRunClient()
			} else {
				client, err = app.newAPIClient(cmd)
			}
			if err != nil {
				return err
			}

			pathParams := make(map[string]string)
			queryParams := make(map[string]string)

			for _, bp := range bound {
				if bp.spec.Location == api.InQuery && !cmd.Flags().Changed(bp.spec.Flag) {
					continue
				}
				var val string
				switch bp.spec.Type {
				case api.TypeInt:
					val = strconv.Itoa(*bp.intVal)
				case api.TypeFloat:
					val = strconv.FormatFloat(*bp.fltVal, 'f', -1, 64)
				case api.TypeBool:
					val = strconv.FormatBool(*bp.blVal)
				default:
					val = *bp.strVal
				}
				if bp.spec.Location == api.InPath {
					pathParams[bp.spec.Name] = val
				} else {
					queryParams[bp.spec.Name] = val
				}
			}

			bodyBytes, err := resolveBody(bodySpec, cmd.InOrStdin())
			if err != nil {
				return err
			}

			var bodyReader io.Reader
			if bodyBytes != nil {
				bodyReader = bytes.NewReader(bodyBytes)
			}

			reqCfg := api.RequestConfig{
				PathParams:  pathParams,
				QueryParams: queryParams,
				Body:        bodyReader,
				Accept:      acceptOverride,
				ContentType: contentTypeOverride,
			}

			if dryRun {
				return executeDryRun(cmd, client, cfg, op, reqCfg, bodyBytes, app.flags.raw)
			}

			status, respBody, err := client.Execute(cmd.Context(), op, reqCfg)
			if err != nil {
				return err
			}

			return output.PrintResponse(cmd.OutOrStdout(), status, respBody, app.flags.raw)
		},
	}

	for i, p := range op.Params {
		desc := p.Description
		if desc == "" {
			desc = p.Name
		}
		if p.Required && !strings.Contains(strings.ToLower(desc), "required") {
			desc += " (required)"
		}

		bp := boundParam{spec: p}
		switch p.Type {
		case api.TypeInt:
			v := 0
			bp.intVal = &v
			cmd.Flags().IntVar(bp.intVal, p.Flag, 0, desc)
		case api.TypeFloat:
			v := 0.0
			bp.fltVal = &v
			cmd.Flags().Float64Var(bp.fltVal, p.Flag, 0, desc)
		case api.TypeBool:
			v := false
			bp.blVal = &v
			cmd.Flags().BoolVar(bp.blVal, p.Flag, false, desc)
		default:
			v := ""
			bp.strVal = &v
			cmd.Flags().StringVar(bp.strVal, p.Flag, "", desc)
		}
		if p.Required {
			_ = cmd.MarkFlagRequired(p.Flag)
		}
		bound[i] = bp
	}

	if op.HasBody {
		cmd.Flags().StringVar(&bodySpec, "body", "", "Request body: inline JSON, @path/to/file, or - for stdin")
		cmd.Flags().StringVar(&contentTypeOverride, "content-type", "", "Override request Content-Type header (default: "+op.ContentType+")")
	}
	cmd.Flags().StringVar(&acceptOverride, "accept", "", "Override Accept header (default: "+op.Accept+")")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Print the resolved API request without sending it")

	return cmd
}

// resolveBody interprets a CLI --body argument:
//   - empty string returns nil (no body)
//   - "-" reads from stdin
//   - "@<path>" reads from the specified file
//   - any other value is used verbatim
func resolveBody(rawBody string, stdin io.Reader) ([]byte, error) {
	if rawBody == "" {
		return nil, nil
	}
	if rawBody == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("reading body from stdin: %w", err)
		}
		return data, nil
	}
	if strings.HasPrefix(rawBody, "@") {
		path := rawBody[1:]
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("reading body file %q: %w", path, err)
		}
		return data, nil
	}
	return []byte(rawBody), nil
}

func executeDryRun(cmd *cobra.Command, client *api.Client, cfg config.Config, op api.Operation, reqCfg api.RequestConfig, bodyBytes []byte, raw bool) error {
	req, err := client.BuildRequest(cmd.Context(), op, reqCfg)
	if err != nil {
		return err
	}
	tok := ""
	if cfg.Token != "" {
		tok = "<redacted>"
	}
	auth.ApplyHeaders(req, tok, cfg.Tenant)
	return output.PrintDryRun(cmd.OutOrStdout(), req, bodyBytes, raw)
}
