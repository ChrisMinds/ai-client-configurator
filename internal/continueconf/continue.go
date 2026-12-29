package continueconf

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"go.yaml.in/yaml/v3"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/filetx"
)

const (
	// Without roles an entry is only listed in Continue's UI; chat/edit/apply
	// is what makes it usable in conversations and code edits.
	entryNamePrefix = "AI Client "
	configName      = "AI Client"
)

var entryRoles = []string{"chat", "edit", "apply"}

func ConfigPathFromDir(dir string) string {
	return filepath.Join(dir, "config.yaml")
}

func DefaultConfigPath() string {
	return ConfigPathFromDir(adapter.ExpandPath(`%USERPROFILE%\.continue`))
}

func Inspect(path string, endpoint adapter.Endpoint) adapter.InspectResult {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return adapter.InspectResult{Status: adapter.StatusNoConfig}
		}
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "配置文件无法读取"}
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "配置文件无法解析"}
	}
	models, _ := cfg["models"].([]any)
	for _, item := range models {
		entry, _ := item.(map[string]any)
		base, _ := entry["apiBase"].(string)
		if endpoint.MatchesURL(base) {
			return adapter.InspectResult{Status: adapter.StatusConfigPending, Reason: "发现已有配置，Key 尚未验证"}
		}
	}
	return adapter.InspectResult{Status: adapter.StatusNoConfig}
}

type ApplyResult struct {
	Path   string
	Backup string
	Action string // created, appended, updated
}

// Apply adds or updates one model entry in ~/.continue/config.yaml using
// yaml.Node round-trips so existing comments survive the edit.
func Apply(dir string, spec adapter.Spec, maxBackups int) (ApplyResult, error) {
	return ApplyMany(dir, []adapter.Spec{spec}, maxBackups)
}

// ApplyMany upserts several model entries in one transaction with a single
// backup and atomic write. Entries are matched by apiBase + model so several
// models can share the same endpoint.
func ApplyMany(dir string, specs []adapter.Spec, maxBackups int) (ApplyResult, error) {
	if len(specs) == 0 {
		return ApplyResult{}, errors.New("至少需要一个模型")
	}
	for _, spec := range specs {
		if spec.ModelID == "" || spec.APIKey == "" || !spec.Endpoint.Valid() {
			return ApplyResult{}, errors.New("model ID、接口地址和 Key 不能为空")
		}
	}
	path := ConfigPathFromDir(dir)
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return ApplyResult{}, err
	}
	action := "created"
	var doc yaml.Node
	if os.IsNotExist(err) || len(bytes.TrimSpace(data)) == 0 {
		doc = *newSkeleton(specs)
	} else {
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return ApplyResult{}, err
		}
		if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
			return ApplyResult{}, errors.New("config.yaml 顶层不是映射，未修改")
		}
		root := doc.Content[0]
		action, err = upsertModelEntries(root, specs)
		if err != nil {
			return ApplyResult{}, err
		}
	}

	if err := os.MkdirAll(dir, 0700); err != nil {
		return ApplyResult{}, err
	}
	backup, err := filetx.Backup(path, maxBackups)
	if err != nil {
		return ApplyResult{}, err
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return ApplyResult{}, err
	}
	if err := filetx.AtomicWrite(path, out, 0600); err != nil {
		return ApplyResult{}, err
	}
	return ApplyResult{Path: path, Backup: backup, Action: action}, nil
}

func newSkeleton(specs []adapter.Spec) *yaml.Node {
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	appendPair(root, "name", configName)
	appendPair(root, "version", "0.0.1")
	appendPair(root, "schema", "v1")
	models := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, spec := range specs {
		models.Content = append(models.Content, entryNode(spec))
	}
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "models"}, models)
	return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}
}

func upsertModelEntries(root *yaml.Node, specs []adapter.Spec) (string, error) {
	models := mappingValue(root, "models")
	if models == nil {
		models = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		root.Content = append(root.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "models"}, models)
	}
	if models.Kind != yaml.SequenceNode {
		return "", fmt.Errorf("models 字段不是列表，未修改")
	}
	updated := false
	added := false
	for _, spec := range specs {
		var target *yaml.Node
		for _, item := range models.Content {
			if item.Kind != yaml.MappingNode {
				continue
			}
			if scalarValue(item, "model") == spec.ModelID && spec.Endpoint.MatchesURL(scalarValue(item, "apiBase")) {
				target = item
				break
			}
		}
		if target != nil {
			setScalar(target, "name", entryNamePrefix+spec.ModelID)
			setScalar(target, "model", spec.ModelID)
			setScalar(target, "apiBase", spec.Endpoint.BaseV1)
			setScalar(target, "apiKey", spec.APIKey)
			if spec.MaxTokens > 0 {
				setMaxTokens(target, spec.MaxTokens)
			}
			updated = true
			continue
		}
		models.Content = append(models.Content, entryNode(spec))
		added = true
	}
	if added {
		return "appended", nil
	}
	if updated {
		return "updated", nil
	}
	return "appended", nil
}

func entryNode(spec adapter.Spec) *yaml.Node {
	entry := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	appendPair(entry, "name", entryNamePrefix+spec.ModelID)
	appendPair(entry, "provider", "openai")
	appendPair(entry, "model", spec.ModelID)
	appendPair(entry, "apiBase", spec.Endpoint.BaseV1)
	appendPair(entry, "apiKey", spec.APIKey)
	roles := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, role := range entryRoles {
		roles.Content = append(roles.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: role})
	}
	entry.Content = append(entry.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "roles"}, roles)
	if spec.MaxTokens > 0 {
		setMaxTokens(entry, spec.MaxTokens)
	}
	return entry
}

func setMaxTokens(entry *yaml.Node, maxTokens int) {
	options := mappingValue(entry, "defaultCompletionOptions")
	if options == nil || options.Kind != yaml.MappingNode {
		options = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for i := 0; i+1 < len(entry.Content); i += 2 {
			if entry.Content[i].Value == "defaultCompletionOptions" {
				entry.Content[i+1] = options
				setIntScalar(options, "maxTokens", maxTokens)
				return
			}
		}
		entry.Content = append(entry.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "defaultCompletionOptions"},
			options)
	}
	setIntScalar(options, "maxTokens", maxTokens)
}

func setIntScalar(root *yaml.Node, key string, value int) {
	text := strconv.Itoa(value)
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			node := root.Content[i+1]
			node.Value = text
			node.Kind = yaml.ScalarNode
			node.Tag = "!!int"
			node.Style = 0
			return
		}
	}
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: text},
	)
}

func mappingValue(root *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			return root.Content[i+1]
		}
	}
	return nil
}

func scalarValue(root *yaml.Node, key string) string {
	node := mappingValue(root, key)
	if node == nil {
		return ""
	}
	return node.Value
}

func appendPair(root *yaml.Node, key, value string) {
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value},
	)
}

func setScalar(root *yaml.Node, key, value string) {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			node := root.Content[i+1]
			node.Value = value
			node.Kind = yaml.ScalarNode
			node.Tag = "!!str"
			node.Style = 0
			return
		}
	}
	appendPair(root, key, value)
}