package prompt

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	einoPrompt "github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/schema"
	"go.yaml.in/yaml/v3"
)

// LoadedTemplate 封装已解析并编译为 Eino ChatTemplate 的提示词模板。
type LoadedTemplate struct {
	Meta      TemplateMeta
	Spec      TemplateSpec
	Template  einoPrompt.ChatTemplate
	variables map[string]VariableSpec
}

// Registry 管理所有从 prompts/ 目录加载的提示词模板。
type Registry struct {
	rootDir   string
	templates map[string]*LoadedTemplate
}

// LoadFromDir 扫描指定目录（如 "prompts"）下的所有 YAML 模板，解析依赖并构建 Eino ChatTemplate。
func LoadFromDir(dir string) (*Registry, error) {
	resolvedDir, err := resolvePromptsDir(dir)
	if err != nil {
		return nil, err
	}

	rawByRelPath := make(map[string]TemplateSpec)
	var relPaths []string

	err = filepath.WalkDir(resolvedDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".yaml" && ext != ".yml" {
			return nil
		}

		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("read prompt template %q: %w", path, readErr)
		}

		var spec TemplateSpec
		if unmarshalErr := yaml.Unmarshal(data, &spec); unmarshalErr != nil {
			return fmt.Errorf("parse prompt yaml %q: %w", path, unmarshalErr)
		}
		if strings.TrimSpace(spec.ID) == "" {
			return fmt.Errorf("prompt template %q missing required field 'id'", path)
		}

		rel, relErr := filepath.Rel(resolvedDir, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		rawByRelPath[rel] = spec
		relPaths = append(relPaths, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Strings(relPaths)

	reg := &Registry{
		rootDir:   resolvedDir,
		templates: make(map[string]*LoadedTemplate, len(relPaths)),
	}

	for _, rel := range relPaths {
		spec := rawByRelPath[rel]
		if existing, dup := reg.templates[spec.ID]; dup {
			return nil, fmt.Errorf("duplicate prompt template id %q in %q and %q", spec.ID, existing.Meta.SourceFile, rel)
		}

		mergedMessages, mergeErr := composeMessages(spec, rawByRelPath)
		if mergeErr != nil {
			return nil, fmt.Errorf("compose template %q (%s): %w", spec.ID, rel, mergeErr)
		}

		formatType, fmtErr := parseFormatType(spec.Format)
		if fmtErr != nil {
			return nil, fmt.Errorf("template %q (%s): %w", spec.ID, rel, fmtErr)
		}

		einoTemplates, buildErr := buildEinoMessages(mergedMessages)
		if buildErr != nil {
			return nil, fmt.Errorf("build eino template %q (%s): %w", spec.ID, rel, buildErr)
		}

		varMap := make(map[string]VariableSpec, len(spec.Variables))
		for _, v := range spec.Variables {
			varMap[v.Name] = v
		}

		reg.templates[spec.ID] = &LoadedTemplate{
			Meta: TemplateMeta{
				ID:           spec.ID,
				Name:         spec.Name,
				Version:      spec.Version,
				Description:  spec.Description,
				OutputFormat: spec.OutputFormat,
				SourceFile:   rel,
			},
			Spec:      spec,
			Template:  einoPrompt.FromMessages(formatType, einoTemplates...),
			variables: varMap,
		}
	}

	return reg, nil
}

// Get 按模板 ID 获取已加载的模板。
func (r *Registry) Get(id string) (*LoadedTemplate, error) {
	tmpl, ok := r.templates[id]
	if !ok {
		return nil, fmt.Errorf("prompt template %q not found", id)
	}
	return tmpl, nil
}

// ChatTemplate 返回原生 Eino ChatTemplate 接口，可直接挂载到 Eino Chain / Graph。
func (r *Registry) ChatTemplate(id string) (einoPrompt.ChatTemplate, error) {
	tmpl, err := r.Get(id)
	if err != nil {
		return nil, err
	}
	return tmpl.Template, nil
}

// List 返回所有已加载模板的元信息列表（按 ID 排序）。
func (r *Registry) List() []TemplateMeta {
	metas := make([]TemplateMeta, 0, len(r.templates))
	for _, tmpl := range r.templates {
		metas = append(metas, tmpl.Meta)
	}
	sort.Slice(metas, func(i, j int) bool {
		return metas[i].ID < metas[j].ID
	})
	return metas
}

// Format 校验必填变量、填充可选变量默认值，并渲染为 Eino []*schema.Message。
func (r *Registry) Format(ctx context.Context, id string, vars map[string]any) ([]*schema.Message, error) {
	tmpl, err := r.Get(id)
	if err != nil {
		return nil, err
	}

	prepared, err := prepareVariables(tmpl.Spec.Variables, vars)
	if err != nil {
		return nil, fmt.Errorf("template %q variable check failed: %w", id, err)
	}

	msgs, err := tmpl.Template.Format(ctx, prepared)
	if err != nil {
		return nil, fmt.Errorf("format template %q failed: %w", id, err)
	}
	return msgs, nil
}

// FormatChampionGuide 渲染单英雄完整攻略的提示词消息列表。
func (r *Registry) FormatChampionGuide(ctx context.Context, input ChampionGuideInput) ([]*schema.Message, error) {
	return r.Format(ctx, TemplateIDChampionGuide, input.ToVars())
}

// FormatAugmentPick 渲染局内海克斯三选一极速决策的提示词消息列表。
func (r *Registry) FormatAugmentPick(ctx context.Context, input AugmentPickInput) ([]*schema.Message, error) {
	return r.Format(ctx, TemplateIDAugmentPick, input.ToVars())
}

// FormatAramChat 渲染多轮自由对话提示词消息列表。
func (r *Registry) FormatAramChat(ctx context.Context, input AramChatInput) ([]*schema.Message, error) {
	return r.Format(ctx, TemplateIDAramChat, input.ToVars())
}

// FormatInputGuard 渲染前置安全与领域相关性判定提示词。
func (r *Registry) FormatInputGuard(ctx context.Context, input InputGuardInput) ([]*schema.Message, error) {
	return r.Format(ctx, TemplateIDInputGuard, input.ToVars())
}

// FormatQueryOptimizer 渲染前置输入词优化与参数归一化提示词。
func (r *Registry) FormatQueryOptimizer(ctx context.Context, input QueryOptimizerInput) ([]*schema.Message, error) {
	return r.Format(ctx, TemplateIDQueryOptimizer, input.ToVars())
}

func composeMessages(spec TemplateSpec, allSpecs map[string]TemplateSpec) ([]MessageSpec, error) {
	var result []MessageSpec
	if inc := strings.TrimSpace(spec.IncludeSystem); inc != "" {
		inc = filepath.ToSlash(inc)
		base, ok := allSpecs[inc]
		if !ok {
			return nil, fmt.Errorf("included system template %q not found", inc)
		}
		result = append(result, base.Messages...)
	}
	result = append(result, spec.Messages...)
	if len(result) == 0 {
		return nil, fmt.Errorf("template has no messages")
	}
	return result, nil
}

func buildEinoMessages(specs []MessageSpec) ([]schema.MessagesTemplate, error) {
	out := make([]schema.MessagesTemplate, 0, len(specs))
	for i, m := range specs {
		role := strings.ToLower(strings.TrimSpace(m.Role))
		switch role {
		case "system":
			out = append(out, schema.SystemMessage(strings.TrimSpace(m.Content)))
		case "user":
			out = append(out, schema.UserMessage(strings.TrimSpace(m.Content)))
		case "assistant":
			out = append(out, schema.AssistantMessage(strings.TrimSpace(m.Content), nil))
		case "placeholder":
			key := strings.TrimSpace(m.Key)
			if key == "" {
				return nil, fmt.Errorf("message[%d] placeholder missing 'key'", i)
			}
			out = append(out, schema.MessagesPlaceholder(key, m.Optional))
		default:
			return nil, fmt.Errorf("message[%d] unsupported role %q", i, m.Role)
		}
	}
	return out, nil
}

func parseFormatType(format string) (schema.FormatType, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "go_template", "gotemplate":
		return schema.GoTemplate, nil
	case "fstring":
		return schema.FString, nil
	case "jinja2":
		return schema.Jinja2, nil
	default:
		return schema.GoTemplate, fmt.Errorf("unsupported format %q", format)
	}
}

func prepareVariables(specs []VariableSpec, input map[string]any) (map[string]any, error) {
	prepared := make(map[string]any, len(input)+len(specs))
	for k, v := range input {
		prepared[k] = v
	}

	var missing []string
	for _, spec := range specs {
		val, exists := prepared[spec.Name]
		if !exists || isEmptyValue(val) {
			if spec.Required {
				missing = append(missing, spec.Name)
				continue
			}
			prepared[spec.Name] = spec.Default
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required variables: %s", strings.Join(missing, ", "))
	}
	return prepared, nil
}

func isEmptyValue(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s) == ""
	}
	return false
}

func resolvePromptsDir(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		dir = "prompts"
	}
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return dir, nil
	}
	if !filepath.IsAbs(dir) {
		if root := findProjectRoot(); root != "" {
			candidate := filepath.Join(root, dir)
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				return candidate, nil
			}
		}
	}
	return "", fmt.Errorf("prompts directory %q not found", dir)
}

func findProjectRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
