package agent

import "ares/internal/llm"

// interruptedToolResult — синтетический результат tool-вызова, оборванного смертью процесса/отменой.
const interruptedToolResult = "Error: interrupted (session resumed)"

// sanitizeHistory возвращает новый срез истории, пригодный для запроса к LLM:
// после каждого assistant с tool_calls идут tool-сообщения на каждый tool_call_id (недостающие
// синтезируются), осиротевшие и дублирующиеся tool-сообщения удаляются, остальной порядок сохраняется.
// Вход не мутируется.
func sanitizeHistory(history []llm.Message) []llm.Message {
	out := make([]llm.Message, 0, len(history))
	for i := 0; i < len(history); i++ {
		msg := history[i]
		if msg.Role == "tool" {
			// tool без предшествующего assistant с tool_calls — осиротевшее сообщение.
			continue
		}
		out = append(out, msg)
		if msg.Role != "assistant" || len(msg.ToolCalls) == 0 {
			continue
		}
		wanted := make(map[string]bool, len(msg.ToolCalls))
		for _, call := range msg.ToolCalls {
			wanted[call.ID] = true
		}
		answered := make(map[string]bool, len(msg.ToolCalls))
		for i+1 < len(history) && history[i+1].Role == "tool" {
			i++
			toolMsg := history[i]
			if !wanted[toolMsg.ToolCallID] || answered[toolMsg.ToolCallID] {
				continue
			}
			answered[toolMsg.ToolCallID] = true
			out = append(out, toolMsg)
		}
		for _, call := range msg.ToolCalls {
			if answered[call.ID] {
				continue
			}
			answered[call.ID] = true
			out = append(out, llm.Message{Role: "tool", ToolCallID: call.ID, Content: interruptedToolResult})
		}
	}
	return out
}
