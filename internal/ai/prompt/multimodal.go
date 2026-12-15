package prompt

import (
	"strings"

	"github.com/cloudwego/eino/schema"
)

// ImageInput 表示待拼装到 Eino UserInputMultiContent 中的单张图片（Base64Data 为原始无前缀 Base64）。
type ImageInput struct {
	Base64Data string
	MIMEType   string
	URL        string
}

// AttachImages 将图片挂载到消息列表最后一条 user 消息的 UserInputMultiContent 中。
// 注意：挂载多模态内容时会清空该条消息的纯文本 Content 字段，避免 OpenAI 兼容协议同时发送 content 与 multi_content 冲突。
func AttachImages(msgs []*schema.Message, images []ImageInput) []*schema.Message {
	if len(msgs) == 0 || len(images) == 0 {
		return msgs
	}

	targetIdx := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i] != nil && msgs[i].Role == schema.User {
			targetIdx = i
			break
		}
	}
	if targetIdx == -1 {
		return msgs
	}

	out := make([]*schema.Message, len(msgs))
	copy(out, msgs)

	orig := msgs[targetIdx]
	cloned := *orig

	var parts []schema.MessageInputPart
	if len(orig.UserInputMultiContent) > 0 {
		parts = append(parts, orig.UserInputMultiContent...)
	} else if text := strings.TrimSpace(orig.Content); text != "" {
		parts = append(parts, schema.MessageInputPart{
			Type: schema.ChatMessagePartTypeText,
			Text: text,
		})
	}

	for _, img := range images {
		if strings.TrimSpace(img.Base64Data) != "" {
			b64 := img.Base64Data
			mime := strings.TrimSpace(img.MIMEType)
			if mime == "" {
				mime = "image/png"
			}
			parts = append(parts, schema.MessageInputPart{
				Type: schema.ChatMessagePartTypeImageURL,
				Image: &schema.MessageInputImage{
					MessagePartCommon: schema.MessagePartCommon{
						Base64Data: &b64,
						MIMEType:   mime,
					},
					Detail: schema.ImageURLDetailAuto,
				},
			})
		} else if strings.TrimSpace(img.URL) != "" {
			u := strings.TrimSpace(img.URL)
			parts = append(parts, schema.MessageInputPart{
				Type: schema.ChatMessagePartTypeImageURL,
				Image: &schema.MessageInputImage{
					MessagePartCommon: schema.MessagePartCommon{
						URL: &u,
					},
					Detail: schema.ImageURLDetailAuto,
				},
			})
		}
	}

	cloned.Content = ""
	cloned.UserInputMultiContent = parts
	out[targetIdx] = &cloned
	return out
}
