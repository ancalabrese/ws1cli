// Code generator: reads specs/manifest.json and emits compact api.Operation
// descriptors under internal/cli/gen/.
package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Manifest lists the API specification files to compile into CLI operations.
type Manifest struct {
	// Product identifies the Workspace ONE product family (e.g. "uem").
	Product string `json:"product"`
	// Release identifies the target product release (e.g. "2607").
	Release string `json:"release"`
	// Specs lists the specification files to process.
	Specs []SpecEntry `json:"specs"`
}

// SpecEntry points to one OpenAPI 3.0 or Swagger 2.0 JSON specification.
type SpecEntry struct {
	// Group is the top-level CLI command group (e.g. "mdm", "mam").
	Group string `json:"group"`
	// Version is the API media-type version (e.g. "1", "2", "3").
	Version string `json:"version"`
	// File is the spec path relative to the manifest directory.
	File string `json:"file"`
}

type paramSpec struct {
	name        string
	flag        string
	location    string // "InPath" or "InQuery"
	paramType   string // "TypeString", "TypeInt", "TypeFloat", "TypeBool"
	required    bool
	description string
}

type opSpec struct {
	group        string
	subgroup     string
	use          string
	short        string
	method       string
	pathTemplate string
	accept       string
	contentType  string
	hasBody      bool
	apiVersion   string
	params       []paramSpec
}

var (
	reTrailingVer = regexp.MustCompile(`(?i)v\d+$`)
	reWS          = regexp.MustCompile(`[\r\n\t]+`)
	reNewPrefix   = regexp.MustCompile(`(?i)^new\s*-\s*`)
	reFlagChar    = regexp.MustCompile(`[^a-z0-9-]`)
	reMultiDash   = regexp.MustCompile(`-+`)
	reMediaSpace  = regexp.MustCompile(`\s+`)
)

var reservedFlags = map[string]bool{
	"body":         true,
	"accept":       true,
	"content-type": true,
	"server":       true,
	"token":        true,
	"tenant":       true,
	"raw":          true,
	"verbose":      true,
	"timeout":      true,
	"help":         true,
}

func main() {
	manifestPath := flag.String("manifest", "specs/manifest.json", "Path to specs manifest JSON")
	outDir := flag.String("out", "internal/cli/gen", "Output directory for generated Go files")
	reservationsPath := flag.String("command-map", "specs/command_map.json", "Path to command name reservations JSON")
	flag.Parse()

	if err := generate(*manifestPath, *outDir, *reservationsPath); err != nil {
		fmt.Fprintf(os.Stderr, "gen_cli: %v\n", err)
		os.Exit(1)
	}
}

func generate(manifestPath, outDir, reservationsPath string) error {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("reading manifest %s: %w", manifestPath, err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return fmt.Errorf("parsing manifest %s: %w", manifestPath, err)
	}

	reservations, err := loadCommandReservations(reservationsPath)
	if err != nil {
		return err
	}

	manifestDir := filepath.Dir(manifestPath)
	var allOps []opSpec

	for _, entry := range manifest.Specs {
		specPath := filepath.Join(manifestDir, entry.File)
		ops, err := parseSpecFile(specPath, entry)
		if err != nil {
			return fmt.Errorf("parsing %s: %w", specPath, err)
		}
		allOps = append(allOps, ops...)
	}

	allOps, updatedReservations, err := resolveCommandNames(allOps, reservations)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", outDir, err)
	}

	byGroup := make(map[string][]opSpec)
	for _, op := range allOps {
		byGroup[op.group] = append(byGroup[op.group], op)
	}

	groups := make([]string, 0, len(byGroup))
	for g := range byGroup {
		groups = append(groups, g)
	}
	sort.Strings(groups)

	product := manifest.Product
	if product == "" {
		product = "uem"
	}

	// Render and format all files in memory before touching outDir so a mid-run
	// formatting error cannot leave a partially deleted package behind.
	type renderedFile struct {
		path  string
		bytes []byte
		label string
	}
	rendered := make([]renderedFile, 0, len(groups)+1)

	for _, g := range groups {
		ops := byGroup[g]
		sort.Slice(ops, func(i, j int) bool {
			if ops[i].subgroup != ops[j].subgroup {
				return ops[i].subgroup < ops[j].subgroup
			}
			return ops[i].use < ops[j].use
		})

		src, err := renderGroupFile(product, g, ops)
		if err != nil {
			return fmt.Errorf("formatting %s_%s.go: %w", product, g, err)
		}
		fname := filepath.Join(outDir, fmt.Sprintf("%s_%s.go", product, g))
		rendered = append(rendered, renderedFile{
			path:  fname,
			bytes: src,
			label: fmt.Sprintf("%s (%d ops)", fname, len(ops)),
		})
	}

	regSrc, err := renderRegistryFile(product, groups)
	if err != nil {
		return fmt.Errorf("formatting registry.go: %w", err)
	}
	regPath := filepath.Join(outDir, "registry.go")
	rendered = append(rendered, renderedFile{
		path:  regPath,
		bytes: regSrc,
		label: fmt.Sprintf("%s (%d groups, %d total ops)", regPath, len(groups), len(allOps)),
	})

	existing, err := filepath.Glob(filepath.Join(outDir, "*.go"))
	if err != nil {
		return err
	}
	for _, f := range existing {
		if err := os.Remove(f); err != nil {
			return fmt.Errorf("removing stale file %s: %w", f, err)
		}
	}

	for _, rf := range rendered {
		if err := os.WriteFile(rf.path, rf.bytes, 0o644); err != nil {
			return fmt.Errorf("writing %s: %w", rf.path, err)
		}
		fmt.Printf("  %s\n", rf.label)
	}

	if err := saveCommandReservations(reservationsPath, updatedReservations); err != nil {
		return err
	}
	fmt.Printf("  %s (%d commands)\n", reservationsPath, len(updatedReservations))
	return nil
}

func parseSpecFile(specPath string, entry SpecEntry) ([]opSpec, error) {
	data, err := os.ReadFile(specPath)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}

	basePath := ""
	if bp, ok := doc["basePath"].(string); ok {
		basePath = normalizeBasePath(bp)
	}

	specVersion := entry.Version
	if specVersion == "" {
		if info, ok := doc["info"].(map[string]any); ok {
			if v, ok := info["version"].(string); ok && v != "" {
				specVersion = v
			}
		}
	}

	paths, _ := doc["paths"].(map[string]any)
	pathKeys := make([]string, 0, len(paths))
	for k := range paths {
		pathKeys = append(pathKeys, k)
	}
	sort.Strings(pathKeys)

	var ops []opSpec
	httpMethods := []string{"get", "post", "put", "delete", "patch", "head", "options"}

	for _, rawPath := range pathKeys {
		pathItem, _ := paths[rawPath].(map[string]any)

		pathLvlParams := extractParams(pathItem["parameters"])

		for _, method := range httpMethods {
			opRaw, ok := pathItem[method]
			if !ok {
				continue
			}
			opMap, ok := opRaw.(map[string]any)
			if !ok {
				continue
			}

			tags := extractStringSlice(opMap["tags"])
			subgroup := "general"
			if len(tags) > 0 {
				subgroup = tagToSubgroup(tags[0])
			}

			fullPath := joinAPIPath(basePath, rawPath)

			merged := make(map[string]map[string]any, len(pathLvlParams))
			maps.Copy(merged, pathLvlParams)
			for k, v := range extractParams(opMap["parameters"]) {
				merged[k] = v
			}

			hasBody := false
			if _, ok := opMap["requestBody"]; ok {
				hasBody = true
			}

			var pathParams, queryParams []paramSpec
			paramKeys := make([]string, 0, len(merged))
			for k := range merged {
				paramKeys = append(paramKeys, k)
			}
			sort.Strings(paramKeys)

			for _, k := range paramKeys {
				pm := merged[k]
				in, _ := pm["in"].(string)
				switch in {
				case "body":
					hasBody = true
				case "path":
					pathParams = append(pathParams, toParamSpec(pm, "InPath", true))
				case "query":
					req, _ := pm["required"].(bool)
					queryParams = append(queryParams, toParamSpec(pm, "InQuery", req))
				}
			}

			// Keep path parameters in URL order.
			urlOrder := map[string]int{}
			for i, seg := range strings.Split(strings.Trim(fullPath, "/"), "/") {
				if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
					urlOrder[seg[1:len(seg)-1]] = i
				}
			}
			sort.Slice(pathParams, func(i, j int) bool {
				return urlOrder[pathParams[i].name] < urlOrder[pathParams[j].name]
			})

			params := deduplicateFlags(pathParams, queryParams)

			accept := pickAccept(opMap, specVersion)
			contentType := pickContentType(opMap)

			summary := cleanShort(stringField(opMap, "summary"))
			if summary == "" {
				summary = strings.ToUpper(method) + " " + fullPath
			}

			ops = append(ops, opSpec{
				group:        entry.Group,
				subgroup:     subgroup,
				use:          opUse(method, fullPath, entry.Group, subgroup),
				short:        summary,
				method:       strings.ToUpper(method),
				pathTemplate: fullPath,
				accept:       accept,
				contentType:  contentType,
				hasBody:      hasBody,
				apiVersion:   specVersion,
				params:       params,
			})
		}
	}

	return ops, nil
}

func normalizeBasePath(bp string) string {
	bp = strings.TrimSpace(bp)
	if bp == "" || bp == "/" {
		return ""
	}
	lower := strings.ToLower(bp)
	if strings.HasPrefix(lower, "/api/") {
		bp = bp[4:]
	} else if lower == "/api" {
		return ""
	}
	return "/" + strings.Trim(bp, "/")
}

func joinAPIPath(basePath, relPath string) string {
	rel := "/" + strings.TrimLeft(relPath, "/")
	if basePath == "" {
		return rel
	}
	if strings.HasPrefix(strings.ToLower(rel), strings.ToLower(basePath)+"/") ||
		strings.EqualFold(rel, basePath) {
		return rel
	}
	return basePath + rel
}

func extractParams(raw any) map[string]map[string]any {
	out := make(map[string]map[string]any)
	list, ok := raw.([]any)
	if !ok {
		return out
	}
	for _, item := range list {
		pm, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := pm["name"].(string)
		in, _ := pm["in"].(string)
		if name != "" && in != "" {
			out[in+":"+name] = pm
		}
	}
	return out
}

func toParamSpec(pm map[string]any, location string, required bool) paramSpec {
	name, _ := pm["name"].(string)
	desc := cleanShort(stringField(pm, "description"))

	rawType, _ := pm["type"].(string)
	if rawType == "" {
		if schema, ok := pm["schema"].(map[string]any); ok {
			rawType, _ = schema["type"].(string)
		}
	}

	pt := "TypeString"
	switch rawType {
	case "integer":
		pt = "TypeInt"
	case "number":
		pt = "TypeFloat"
	case "boolean":
		pt = "TypeBool"
	}

	return paramSpec{
		name:        name,
		flag:        safeFlagName(name),
		location:    location,
		paramType:   pt,
		required:    required,
		description: desc,
	}
}

func deduplicateFlags(pathParams, queryParams []paramSpec) []paramSpec {
	used := make(map[string]bool)
	out := make([]paramSpec, 0, len(pathParams)+len(queryParams))

	assign := func(p paramSpec, suffix string) paramSpec {
		f := p.flag
		if f == "" {
			f = "param"
		}
		if reservedFlags[f] || used[f] {
			f = f + "-" + suffix
		}
		orig := f
		for i := 2; reservedFlags[f] || used[f]; i++ {
			f = fmt.Sprintf("%s-%d", orig, i)
		}
		used[f] = true
		p.flag = f
		return p
	}

	for _, p := range pathParams {
		out = append(out, assign(p, "path"))
	}
	for _, p := range queryParams {
		out = append(out, assign(p, "query"))
	}
	return out
}

func pickAccept(opMap map[string]any, specVersion string) string {
	produces := extractStringSlice(opMap["produces"])
	// Also check OpenAPI 3.0 responses.*.content keys.
	if len(produces) == 0 {
		if resps, ok := opMap["responses"].(map[string]any); ok {
			for _, code := range []string{"200", "201", "202"} {
				if r, ok := resps[code].(map[string]any); ok {
					if content, ok := r["content"].(map[string]any); ok {
						for ct := range content {
							produces = append(produces, ct)
						}
					}
				}
			}
			sort.Strings(produces)
		}
	}

	normalized := make([]string, 0, len(produces))
	for _, p := range produces {
		p = reMediaSpace.ReplaceAllString(strings.TrimSpace(p), "")
		if p != "" {
			normalized = append(normalized, p)
		}
	}

	for _, p := range normalized {
		if strings.HasPrefix(p, "application/json") {
			return p
		}
	}
	for _, p := range normalized {
		if strings.HasPrefix(p, "application/scim+json") {
			return p
		}
	}
	if len(normalized) > 0 {
		return normalized[0]
	}
	if specVersion != "" && specVersion != "1" {
		return "application/json;version=" + specVersion
	}
	return "application/json"
}

func pickContentType(opMap map[string]any) string {
	consumes := extractStringSlice(opMap["consumes"])
	if len(consumes) == 0 {
		if rb, ok := opMap["requestBody"].(map[string]any); ok {
			if content, ok := rb["content"].(map[string]any); ok {
				for ct := range content {
					consumes = append(consumes, ct)
				}
				sort.Strings(consumes)
			}
		}
	}

	preferred := []string{
		"application/json",
		"application/scim+json",
		"application/json-patch+json",
		"multipart/form-data",
	}
	for _, want := range preferred {
		for _, c := range consumes {
			if strings.EqualFold(strings.TrimSpace(c), want) {
				return want
			}
		}
	}
	if len(consumes) > 0 {
		return strings.TrimSpace(consumes[0])
	}
	return "application/json"
}

// tagToSubgroup converts a Swagger/OpenAPI tag like "SmartGroupsV2" or "MEMDevices"
// into a clean kebab-case subgroup name ("smart-groups", "mem-devices").
func tagToSubgroup(tag string) string {
	s := strings.TrimSpace(tag)
	s = reTrailingVer.ReplaceAllString(s, "")
	if s == "" {
		s = strings.TrimSpace(tag)
	}
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			b.WriteByte('-')
			continue
		}
		if unicode.IsUpper(r) && i > 0 {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				b.WriteByte('-')
			}
		}
		b.WriteRune(unicode.ToLower(r))
	}
	res := reMultiDash.ReplaceAllString(b.String(), "-")
	res = strings.Trim(res, "-")
	if res == "" {
		return "general"
	}
	return res
}

// opUse builds a concise command name under <group> <subgroup>, stripping
// redundant leading group/subgroup segments and {param} placeholders.
func opUse(method, fullPath, group, subgroup string) string {
	segs := strings.Split(strings.Trim(fullPath, "/"), "/")
	if len(segs) > 0 && strings.EqualFold(segs[0], group) {
		segs = segs[1:]
	}
	compactSub := strings.ReplaceAll(subgroup, "-", "")
	if len(segs) > 0 {
		first := strings.ToLower(strings.ReplaceAll(segs[0], "-", ""))
		first = strings.ReplaceAll(first, "_", "")
		if first == compactSub {
			segs = segs[1:]
		}
	}

	parts := []string{strings.ToLower(method)}
	for _, seg := range segs {
		clean := strings.TrimLeft(seg, ".")
		if strings.HasPrefix(clean, "{") && strings.HasSuffix(clean, "}") {
			continue
		}
		clean = safeFlagName(clean)
		if clean != "" {
			parts = append(parts, clean)
		}
	}
	return strings.Join(parts, "-")
}

func opVersion(op opSpec) string {
	return cmp.Or(op.apiVersion, "1")
}

func opKey(op opSpec) string {
	return fmt.Sprintf("%s %s@v%s", op.method, op.pathTemplate, opVersion(op))
}

func opPathParamSuffix(op opSpec) string {
	var names []string
	for _, p := range op.params {
		if p.location == "InPath" {
			if f := safeFlagName(p.name); f != "" {
				names = append(names, f)
			}
		}
	}
	return strings.Join(names, "-")
}

func loadCommandReservations(path string) (map[string]string, error) {
	if path == "" {
		return nil, errors.New("command reservations path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("reading command reservations %s: %w", path, err)
	}
	var reservations map[string]string
	if err := json.Unmarshal(data, &reservations); err != nil {
		return nil, fmt.Errorf("parsing command reservations %s: %w", path, err)
	}
	if reservations == nil {
		reservations = map[string]string{}
	}
	return reservations, nil
}

func saveCommandReservations(path string, reservations map[string]string) error {
	data, err := json.MarshalIndent(reservations, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling command reservations %s: %w", path, err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("writing command reservations %s: %w", path, err)
	}
	return nil
}

// resolveCommandNames applies reserved names from reservations and deterministically
// disambiguates any remaining collisions via -by-<params>, -v<version>, or -<n>.
func resolveCommandNames(ops []opSpec, reservations map[string]string) ([]opSpec, map[string]string, error) {
	type cmdKey struct{ group, subgroup, use string }

	// Sort deterministically so collision suffixes (-2, -3) are stable across runs.
	sort.Slice(ops, func(i, j int) bool {
		if ops[i].group != ops[j].group {
			return ops[i].group < ops[j].group
		}
		if ops[i].subgroup != ops[j].subgroup {
			return ops[i].subgroup < ops[j].subgroup
		}
		if ops[i].use != ops[j].use {
			return ops[i].use < ops[j].use
		}
		if vi, vj := opVersion(ops[i]), opVersion(ops[j]); vi != vj {
			return vi < vj
		}
		if ops[i].pathTemplate != ops[j].pathTemplate {
			return ops[i].pathTemplate < ops[j].pathTemplate
		}
		return ops[i].method < ops[j].method
	})

	seenKeys := make(map[string]bool, len(ops))
	for _, op := range ops {
		k := opKey(op)
		if seenKeys[k] {
			return nil, nil, fmt.Errorf("duplicate operation key %q", k)
		}
		seenKeys[k] = true
	}

	used := make(map[cmdKey]string, len(ops))
	reserved := make([]bool, len(ops))

	// Pass 1: apply and reserve all existing command name reservations.
	for i := range ops {
		k := opKey(ops[i])
		reservedCmd, ok := reservations[k]
		if !ok {
			continue
		}
		fields := strings.Fields(reservedCmd)
		if len(fields) != 3 {
			return nil, nil, fmt.Errorf("invalid command reservation for %q: %q (expected \"<group> <subgroup> <use>\")", k, reservedCmd)
		}
		ops[i].group = fields[0]
		ops[i].subgroup = fields[1]
		ops[i].use = fields[2]
		ck := cmdKey{ops[i].group, ops[i].subgroup, ops[i].use}
		if prev, exists := used[ck]; exists {
			return nil, nil, fmt.Errorf("duplicate reserved command %q for %q and %q", reservedCmd, prev, k)
		}
		used[ck] = k
		reserved[i] = true
	}

	// Pass 2: group unreserved ops by their base (group, subgroup, use).
	baseGroups := make(map[cmdKey][]int)
	for i := range ops {
		if reserved[i] {
			continue
		}
		ck := cmdKey{ops[i].group, ops[i].subgroup, ops[i].use}
		baseGroups[ck] = append(baseGroups[ck], i)
	}

	// Pass 2a: disambiguate colliding groups via -by-<params> when path params differ
	// or when an unreserved parameterized op collides with a reserved command.
	for ck, idxs := range baseGroups {
		collidesWithReserved := used[ck] != ""
		if len(idxs) <= 1 && !collidesWithReserved {
			continue
		}
		distinct := make(map[string]bool)
		for _, idx := range idxs {
			distinct[opPathParamSuffix(ops[idx])] = true
		}
		if len(distinct) > 1 || collidesWithReserved {
			for _, idx := range idxs {
				if suf := opPathParamSuffix(ops[idx]); suf != "" {
					ops[idx].use = ops[idx].use + "-by-" + suf
				}
			}
		}
	}

	// Pass 2b: for any still-colliding unreserved ops, append -v<version> on versions > 1.
	verCounts := make(map[cmdKey]int)
	for i := range ops {
		if reserved[i] {
			continue
		}
		verCounts[cmdKey{ops[i].group, ops[i].subgroup, ops[i].use}]++
	}
	for i := range ops {
		if reserved[i] {
			continue
		}
		ck := cmdKey{ops[i].group, ops[i].subgroup, ops[i].use}
		if v := opVersion(ops[i]); (verCounts[ck] > 1 || used[ck] != "") && v != "1" {
			ops[i].use = fmt.Sprintf("%s-v%s", ops[i].use, v)
		}
	}

	// Pass 2c: finalize unique names (fallback to -2, -3, ... if still colliding).
	for i := range ops {
		if reserved[i] {
			continue
		}
		ck := cmdKey{ops[i].group, ops[i].subgroup, ops[i].use}
		if used[ck] != "" {
			orig := ops[i].use
			for n := 2; ; n++ {
				cand := fmt.Sprintf("%s-%d", orig, n)
				candKey := cmdKey{ops[i].group, ops[i].subgroup, cand}
				if used[candKey] == "" {
					ops[i].use = cand
					ck = candKey
					break
				}
			}
		}
		used[ck] = opKey(ops[i])
	}

	updated := make(map[string]string, len(ops))
	for _, op := range ops {
		updated[opKey(op)] = fmt.Sprintf("%s %s %s", op.group, op.subgroup, op.use)
	}
	return ops, updated, nil
}

func renderGroupFile(product, group string, ops []opSpec) ([]byte, error) {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "// Code generated by gen_cli. DO NOT EDIT.\n\n")
	fmt.Fprintf(&buf, "package gen\n\n")
	fmt.Fprintf(&buf, "import \"github.com/ancalabrese/ws1cli/internal/api\"\n\n")
	fmt.Fprintf(&buf, "var %s%sOps = []api.Operation{\n", product, capitalize(group))

	for _, op := range ops {
		fmt.Fprintf(&buf, "\t{\n")
		fmt.Fprintf(&buf, "\t\tGroup: %q,\n", op.group)
		fmt.Fprintf(&buf, "\t\tSubgroup: %q,\n", op.subgroup)
		fmt.Fprintf(&buf, "\t\tUse: %q,\n", op.use)
		fmt.Fprintf(&buf, "\t\tShort: %q,\n", op.short)
		fmt.Fprintf(&buf, "\t\tMethod: %q,\n", op.method)
		fmt.Fprintf(&buf, "\t\tPathTemplate: %q,\n", op.pathTemplate)
		fmt.Fprintf(&buf, "\t\tAccept: %q,\n", op.accept)
		if op.hasBody {
			fmt.Fprintf(&buf, "\t\tContentType: %q,\n", op.contentType)
			fmt.Fprintf(&buf, "\t\tHasBody: true,\n")
		}
		if len(op.params) > 0 {
			fmt.Fprintf(&buf, "\t\tParams: []api.ParamSpec{\n")
			for _, p := range op.params {
				fmt.Fprintf(&buf, "\t\t\t{Name: %q, Flag: %q, Location: api.%s, Type: api.%s, Required: %t, Description: %q},\n",
					p.name, p.flag, p.location, p.paramType, p.required, p.description)
			}
			fmt.Fprintf(&buf, "\t\t},\n")
		}
		fmt.Fprintf(&buf, "\t},\n")
	}

	fmt.Fprintf(&buf, "}\n")
	return format.Source(buf.Bytes())
}

func renderRegistryFile(product string, groups []string) ([]byte, error) {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "// Code generated by gen_cli. DO NOT EDIT.\n\n")
	fmt.Fprintf(&buf, "package gen\n\n")
	fmt.Fprintf(&buf, "import \"github.com/ancalabrese/ws1cli/internal/api\"\n\n")
	fmt.Fprintf(&buf, "// Operations returns all generated Workspace ONE API operation descriptors.\n")
	fmt.Fprintf(&buf, "func Operations() []api.Operation {\n")
	fmt.Fprintf(&buf, "\tvar all []api.Operation\n")
	for _, g := range groups {
		fmt.Fprintf(&buf, "\tall = append(all, %s%sOps...)\n", product, capitalize(g))
	}
	fmt.Fprintf(&buf, "\treturn all\n")
	fmt.Fprintf(&buf, "}\n")
	return format.Source(buf.Bytes())
}

func extractStringSlice(raw any) []string {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func stringField(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func cleanShort(s string) string {
	s = reWS.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)
	s = reNewPrefix.ReplaceAllString(s, "")
	runes := []rune(s)
	if len(runes) > 120 {
		s = string(runes[:120])
	}
	return s
}

func safeFlagName(name string) string {
	s := reFlagChar.ReplaceAllString(strings.ToLower(name), "-")
	s = reMultiDash.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
