package service

import (
	"context"
	"testing"

	einoModel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type stubChatModel struct {
	tag string
}

func (m *stubChatModel) Generate(context.Context, []*schema.Message, ...einoModel.Option) (*schema.Message, error) {
	return schema.AssistantMessage(m.tag, nil), nil
}

func (m *stubChatModel) Stream(context.Context, []*schema.Message, ...einoModel.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, nil
}

func (m *stubChatModel) BindTools([]*schema.ToolInfo) error { return nil }

func TestSelectChatTargetVisionRouting(t *testing.T) {
	dsModel := &stubChatModel{tag: "deepseek-flash"}
	qwenModel := &stubChatModel{tag: "qwen4-max"}
	textOnlyModel := &stubChatModel{tag: "deepseek-chat"}

	svc := NewChatService(
		nil,
		dsModel,
		nil,
		nil,
		"chase-spark",
		20,
		WithChatMultimodal(dsModel, nil),
		WithChatModels([]ChatModelEntry{
			{ID: "chase-spark", Provider: "deepseek", ModelName: "deepseek-flash", SupportsVision: true, ChatModel: dsModel},
			{ID: "chase-nova", Provider: "qwen", ModelName: "qwen4-max", SupportsVision: true, ChatModel: qwenModel},
			{ID: "chase-text", Provider: "textonly", ModelName: "text-only", SupportsVision: false, ChatModel: textOnlyModel},
		}, "chase-spark"),
	)

	cases := []struct {
		name         string
		hasImages    bool
		requested    string
		wantPublicID string
		wantBackend  string
	}{
		{"default text", false, "", "chase-spark", "deepseek-flash"},
		{"default vision", true, "", "chase-spark", "deepseek-flash"},
		{"explicit chase-spark vision", true, "chase-spark", "chase-spark", "deepseek-flash"},
		{"explicit chase-nova vision", true, "chase-nova", "chase-nova", "qwen4-max"},
		{"explicit chase-nova text", false, "chase-nova", "chase-nova", "qwen4-max"},
		{"text-only fallback on vision", true, "chase-text", "chase-spark", "deepseek-flash"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotModel, _, gotName := svc.selectChatTarget(tc.hasImages, tc.requested)
			if gotName != tc.wantPublicID {
				t.Fatalf("selectChatTarget(%v, %q) public id = %q, want %q", tc.hasImages, tc.requested, gotName, tc.wantPublicID)
			}
			stub, ok := gotModel.(*stubChatModel)
			if !ok || stub.tag != tc.wantBackend {
				t.Fatalf("selectChatTarget(%v, %q) backend model = %#v, want tag %q", tc.hasImages, tc.requested, gotModel, tc.wantBackend)
			}
		})
	}
}
