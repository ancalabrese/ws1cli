package api

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// ParamLocation specifies where a parameter is sent in an HTTP request.
type ParamLocation uint8

const (
	// InPath places a parameter in the URL path template.
	InPath ParamLocation = iota
	// InQuery places a parameter in the URL query string.
	InQuery
)

// ParamType specifies the CLI flag type for a parameter.
type ParamType uint8

const (
	// TypeString represents a string CLI flag.
	TypeString ParamType = iota
	// TypeInt represents an integer CLI flag.
	TypeInt
	// TypeFloat represents a floating-point CLI flag.
	TypeFloat
	// TypeBool represents a boolean CLI flag.
	TypeBool
)

// ParamSpec describes a single path or query parameter for an API operation.
type ParamSpec struct {
	// Name is the parameter name as defined in the OpenAPI/Swagger specification.
	Name string
	// Flag is the normalized CLI flag name (without leading dashes).
	Flag string
	// Location indicates whether the parameter belongs in the path or query string.
	Location ParamLocation
	// Type determines which pflag type is bound for this parameter.
	Type ParamType
	// Required reports whether the CLI enforces this parameter as mandatory.
	Required bool
	// Description is the help text shown for the CLI flag.
	Description string
}

// Operation describes a single Workspace ONE REST API endpoint.
type Operation struct {
	// Group is the top-level API family (e.g. "mdm", "mam", "system").
	Group string
	// Subgroup is the resource group under Group (e.g. "devices", "apps").
	Subgroup string
	// Use is the Cobra leaf command name under Subgroup.
	Use string
	// Short is the one-line summary shown in Cobra help output.
	Short string
	// Method is the uppercase HTTP method (e.g. "GET", "POST").
	Method string
	// PathTemplate is the relative API path with {param} placeholders.
	PathTemplate string
	// Accept is the default Accept header (including media-type version).
	Accept string
	// ContentType is the default request Content-Type header when HasBody is true.
	ContentType string
	// HasBody reports whether this operation accepts a request body.
	HasBody bool
	// Params lists all path and query parameters for this operation.
	Params []ParamSpec
}

// RequestConfig holds runtime values for executing an Operation.
type RequestConfig struct {
	// PathParams maps URL template placeholder names to their values.
	PathParams map[string]string
	// QueryParams maps query parameter names to their values.
	QueryParams map[string]string
	// Body provides the optional HTTP request body.
	Body io.Reader
	// Accept optionally overrides Operation.Accept.
	Accept string
	// ContentType optionally overrides Operation.ContentType.
	ContentType string
}

// Client executes Operation descriptors against a configured base URL.
type Client struct {
	// BaseURL is the root API URL (e.g. "https://as1831.awmdm.com/API").
	BaseURL string
	// HTTPClient is the underlying HTTP client; http.DefaultClient is used if nil.
	HTTPClient *http.Client
	// Verbose logs HTTP request and response metadata to ErrOut when true.
	Verbose bool
	// ErrOut receives verbose request/response logs.
	ErrOut io.Writer
}

// BuildRequest constructs the HTTP request for op without sending it.
func (c *Client) BuildRequest(ctx context.Context, op Operation, cfg RequestConfig) (*http.Request, error) {
	reqURL, err := buildURL(c.BaseURL, op.PathTemplate, cfg.PathParams, cfg.QueryParams)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, op.Method, reqURL, cfg.Body)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", cmp.Or(cfg.Accept, op.Accept, "application/json"))

	if cfg.Body != nil {
		ct := cmp.Or(cfg.ContentType, op.ContentType, "application/json")
		req.Header.Set("Content-Type", ct)
	}

	return req, nil
}

// Execute builds and sends the HTTP request for op and returns the status code and response body.
func (c *Client) Execute(ctx context.Context, op Operation, cfg RequestConfig) (int, []byte, error) {
	req, err := c.BuildRequest(ctx, op, cfg)
	if err != nil {
		return 0, nil, err
	}

	if c.Verbose && c.ErrOut != nil {
		fmt.Fprintf(c.ErrOut, "> %s %s\n", req.Method, req.URL.String())
		if accept := req.Header.Get("Accept"); accept != "" {
			fmt.Fprintf(c.ErrOut, "> Accept: %s\n", accept)
		}
		if ct := req.Header.Get("Content-Type"); ct != "" {
			fmt.Fprintf(c.ErrOut, "> Content-Type: %s\n", ct)
		}
	}

	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}

	if c.Verbose && c.ErrOut != nil {
		fmt.Fprintf(c.ErrOut, "< HTTP %d (%d bytes)\n", resp.StatusCode, len(body))
	}

	return resp.StatusCode, body, nil
}

// ResolveBody interprets a CLI --body argument:
//   - empty string returns nil
//   - "-" reads from stdin
//   - "@<path>" reads from the specified file
//   - any other value is used verbatim as the request body
func ResolveBody(rawBody string, stdin io.Reader) (io.Reader, error) {
	if rawBody == "" {
		return nil, nil
	}
	if rawBody == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("reading body from stdin: %w", err)
		}
		return bytes.NewReader(data), nil
	}
	if strings.HasPrefix(rawBody, "@") {
		path := rawBody[1:]
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("reading body file %q: %w", path, err)
		}
		return bytes.NewReader(data), nil
	}
	return strings.NewReader(rawBody), nil
}

func buildURL(baseURL, pathTemplate string, pathParams, queryParams map[string]string) (string, error) {
	resolved := pathTemplate
	for k, v := range pathParams {
		if v == "" {
			return "", fmt.Errorf("empty value for path parameter %q", k)
		}
		resolved = strings.ReplaceAll(resolved, "{"+k+"}", url.PathEscape(v))
	}
	if strings.Contains(resolved, "{") && strings.Contains(resolved, "}") {
		return "", fmt.Errorf("unresolved path parameter in %q", resolved)
	}

	full := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(resolved, "/")
	u, err := url.Parse(full)
	if err != nil {
		return "", fmt.Errorf("invalid request URL %q: %w", full, err)
	}

	if len(queryParams) > 0 {
		q := u.Query()
		for k, v := range queryParams {
			q.Set(k, v)
		}
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}
