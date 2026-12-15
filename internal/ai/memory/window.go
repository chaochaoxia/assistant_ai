package memory

import (
	"encoding/json"
	"fmt"
	"strings"

	"assistant_ai/internal/model"
	"github.com/cloudwego/eino/schema"
)

const defaultMaxMessages = 20

// BuildHistory 将持久化的历史消息裁剪为最近 maxMessages 条，并转换为 Eino []*schema.Message。
// 多模态省 Token 策略：历史消息绝不重复回传旧图片 Base64，仅保留历史文本并在含附件的历史用户消息后附轻量提示标记。
func BuildHistory(messages []model.Message, maxMessages int) []*schema.Message {
	if len(messages) == 0 {
		return nil
	}
	if maxMessages <= 0 {
		maxMessages = defaultMaxMessages
	}
	if len(messages) > maxMessages {
		messages = messages[len(messages)-maxMessages:]
	}

	out := make([]*schema.Message, 0, len(messages))
	for _, m := range messages {
		content := strings.TrimSpace(m.Content)
		attCount := countAttachments(m.Attachments)
		if m.Role == model.RoleUser && attCount > 0 {
			note := fmt.Sprintf("[用户此前上传了%d张游戏截图]", attCount)
			if content == "" {
				content = note
			} else {
				content = content + "\n" + note
			}
		}
		if content == "" {
			continue
		}
		switch m.Role {
		case model.RoleUser:
			out = append(out, schema.UserMessage(content))
		case model.RoleAssistant:
			out = append(out, schema.AssistantMessage(content, nil))
		case model.RoleSystem:
			out = append(out, schema.SystemMessage(content))
		}
	}
	return out
}

func countAttachments(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var refs []model.MessageAttachmentRef
	if err := json.Unmarshal(raw, &refs); err != nil {
		return 0
	}
	return len(refs)
}

// AutoTitle 根据首条用户消息生成简洁的会话标题。
func AutoTitle(text string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = 24
	}
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
	if cleaned == "" {
		return model.DefaultConversationTitle
	}
	runes := []rune(cleaned)
	if len(runes) <= maxRunes {
		return cleaned
	}
	return string(runes[:maxRunes]) + "..."
}
