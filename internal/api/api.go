package api

import (
	"bytes"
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
	InPath ParamLocation = iota
	InQuery
)

// ParamType specifies the CLI flag type for a parameter.
type ParamType uint8

const (
	TypeString ParamType = iota
	TypeInt
	TypeFloat
	TypeBool
)

// ParamSpec describes a single path or query parameter for an API operation.
type ParamSpec struct {
	Name        string
	Flag        string
	Location    ParamLocation
	Type        ParamType
	Required    bool
	Description string
}

// Operation describes a single Workspace ONE REST API endpoint.
type Operation struct {
	Group        string
	Subgroup     string
	Use          string
	Short        string
	Method       string
	PathTemplate string
	Accept       string
	ContentType  string
	HasBody      bool
	Params       []ParamSpec
}

// RequestInput holds runtime values for executing an Operation.
type RequestInput struct {
	PathParams          map[string]string
	QueryParams         map[string]string
	Body                io.Reader
	AcceptOverride      string
	ContentTypeOverride string
}

// Client executes Operation descriptors against a configured base URL.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
	Verbose    bool
	ErrOut     io.Writer
}

// Execute builds and sends the HTTP request for op and returns the status code and response body.
func (c *Client) Execute(ctx context.Context, op Operation, in RequestInput) (int, []byte, error) {
	reqURL, err := buildURL(c.BaseURL, op.PathTemplate, in.PathParams, in.QueryParams)
	if err != nil {
		return 0, nil, err
	}

	req, err := http.NewRequestWithContext(ctx, op.Method, reqURL, in.Body)
	if err != nil {
		return 0, nil, err
	}

	accept := op.Accept
	if in.AcceptOverride != "" {
		accept = in.AcceptOverride
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}

	if in.Body != nil {
		ct := op.ContentType
		if in.ContentTypeOverride != "" {
			ct = in.ContentTypeOverride
		}
		if ct == "" {
			ct = "application/json"
		}
		req.Header.Set("Content-Type", ct)
	}

	if c.Verbose && c.ErrOut != nil {
		fmt.Fprintf(c.ErrOut, "> %s %s\n", req.Method, req.URL.String())
		if accept != "" {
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
func ResolveBody(spec string, stdin io.Reader) (io.Reader, error) {
	if spec == "" {
		return nil, nil
	}
	if spec == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("reading body from stdin: %w", err)
		}
		return bytes.NewReader(data), nil
	}
	if strings.HasPrefix(spec, "@") {
		path := spec[1:]
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("reading body file %q: %w", path, err)
		}
		return bytes.NewReader(data), nil
	}
	return strings.NewReader(spec), nil
}

func buildURL(baseURL, pathTemplate string, pathParams, queryParams map[string]string) (string, error) {
	resolved := pathTemplate
	for k, v := range pathParams {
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
