package manifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/stanimirivanov/deployment-primitives/strictjson"
	"go.yaml.in/yaml/v3"
)

func local(v any) bool {
	switch item := v.(type) {
	case map[string]any:
		for k, child := range item {
			s, _ := child.(string)
			switch k {
			case "$ref", "$recursiveRef", "$dynamicRef":
				if !strings.HasPrefix(s, "#") {
					return false
				}
			case "$id", "id":
				if _, ok := child.(string); ok {
					return false
				}
			case "$schema":
				if s != "http://json-schema.org/schema#" && s != "http://json-schema.org/draft-07/schema#" {
					return false
				}
			}
			if !local(child) {
				return false
			}
		}
	case []any:
		for _, child := range item {
			if !local(child) {
				return false
			}
		}
	}
	return true
}

func validated(raw []byte) bool {
	obj, err := strictjson.DecodeObject(raw, strictjson.Limits{MaxBytes: int64(len(raw)), MaxDepth: 32})
	summary, _ := obj["summary"].(map[string]any)
	return err == nil && summary["valid"] == json.Number("1") && summary["invalid"] == json.Number("0") && summary["errors"] == json.Number("0") && summary["skipped"] == json.Number("0")
}

func stage(dir string, inputs []byte, p Profile) ([]string, error) {
	write := func(name string, data []byte) bool { return os.WriteFile(filepath.Join(dir, name), data, 0400) == nil }
	if p.Engine == "helm" {
		if os.MkdirAll(filepath.Join(dir, "chart/templates"), 0700) != nil || !write("chart/Chart.yaml", []byte("apiVersion: v2\nname: checked\nversion: 1.0.0\n")) || !write("chart/templates/resource.yaml", inputs) {
			return nil, ErrStage
		}
		return []string{"helm", "template", "checked", "./chart", "--kube-version", p.Kubernetes}, nil
	}
	docs, err := parse(inputs, p.MaxBytes)
	if err != nil {
		return nil, err
	}
	var stream bytes.Buffer
	for _, doc := range docs {
		stream.WriteString("---\n")
		stream.Write(doc.JSON())
		stream.WriteByte('\n')
	}
	if !write("resources.yaml", stream.Bytes()) || !write("kustomization.yaml", []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: [resources.yaml]\n")) {
		return nil, ErrStage
	}
	return []string{"kustomize", "build", "."}, nil
}

var (
	nameRE  = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
	apiRE   = regexp.MustCompile(`^([a-z0-9.-]+/)?v[0-9]+((alpha|beta)[0-9]+)?$`)
	kindRE  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)
	legacy  = regexp.MustCompile(`(?i)^(y|yes|n|no|on|off|true|false|null|~|[-+]?[0-9_]+(:[0-5]?[0-9])+(\.[0-9_]*)?)$`)
	integer = regexp.MustCompile(`^(0|-?[1-9][0-9]*)$`)
)

func valid(id Identity) bool {
	return apiRE.MatchString(id.APIVersion) && kindRE.MatchString(id.Kind) && !strings.HasSuffix(id.Kind, "List") && id.Kind != "Kustomization" && nameRE.MatchString(id.Name) && (id.Namespace == "" || nameRE.MatchString(id.Namespace))
}

func parse(raw []byte, remaining int64) (Documents, error) {
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	if !utf8.Valid(raw) || bytes.ContainsAny(raw, "\x00\r\u0085\u2028\u2029\ufeff") {
		return nil, ErrDocuments
	}
	// yaml.v3 drops the non-specific ! tag from Node.Style. Index token
	// starts in rune columns so a quoted exclamation mark remains data.
	tags := make(map[position]bool)
	line, col := 1, 1
	for _, r := range string(raw) {
		if r == '!' {
			tags[position{line, col}] = true
		}
		col++
		if r == '\n' {
			line++
			col = 1
		}
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var docs Documents
	for {
		var n yaml.Node
		err := dec.Decode(&n)
		if err == io.EOF && len(docs) > 0 {
			return docs, nil
		}
		if err != nil || len(n.Content) != 1 || !unambiguous(n.Content[0], 0, tags) {
			return nil, ErrDocuments
		}
		var obj map[string]any
		if n.Decode(&obj) != nil {
			return nil, ErrDocuments
		}
		api, _ := obj["apiVersion"].(string)
		kind, _ := obj["kind"].(string)
		meta, _ := obj["metadata"].(map[string]any)
		name, _ := meta["name"].(string)
		ns, ok := meta["namespace"].(string)
		if _, present := meta["namespace"]; present && (!ok || ns == "") {
			return nil, ErrDocuments
		}
		id := Identity{api, kind, ns, name}
		if !valid(id) {
			return nil, ErrDocuments
		}
		annotations, _ := meta["annotations"].(map[string]any)
		for k := range annotations {
			if strings.HasPrefix(k, "config.kubernetes.io/") || strings.HasPrefix(k, "internal.config.kubernetes.io/") {
				return nil, ErrDocuments
			}
		}
		data, err := json.Marshal(obj)
		remaining -= int64(len(data))
		if err != nil || remaining < 0 {
			return nil, ErrDocuments
		}
		docs = append(docs, Document{id, sha256.Sum256(data), func() []byte { return bytes.Clone(data) }})
	}
}

type position struct{ line, col int }

func unambiguous(n *yaml.Node, depth int, tags map[position]bool) bool {
	if tags[position{n.Line, n.Column}] || depth > 128 || n.Anchor != "" || n.Style&yaml.TaggedStyle != 0 {
		return false
	}
	switch n.Kind {
	case yaml.MappingNode, yaml.SequenceNode:
		for i, c := range n.Content {
			if n.Kind == yaml.MappingNode && i%2 == 0 && c.Tag != "!!str" {
				return false
			}
			if !unambiguous(c, depth+1, tags) {
				return false
			}
		}
		return true
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!str":
			return n.Style != 0 || !legacy.MatchString(n.Value)
		case "!!int":
			return integer.MatchString(n.Value) && len(n.Value) <= 15
		case "!!null":
			return n.Value == "null"
		case "!!bool":
			return n.Value == "true" || n.Value == "false"
		}
	}
	return false
}
