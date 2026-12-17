package service

import "encoding/json"

// _bulkRecordsPerRateUnit is how many upserted records count as one write
// against the expensive rate limit.
const _bulkRecordsPerRateUnit = 10

// MCPToolRateCost returns how many rate-limit units one call of a tool costs.
// Bulk tools are weighted by batch size so a large batch cannot cost the
// same as a single update; every other call costs one unit.
func MCPToolRateCost(toolName string, arguments json.RawMessage) int64 {
	if len(arguments) == 0 {
		return 1
	}
	switch toolName {
	case "upsert_crm_records":
		var input struct {
			Records []json.RawMessage `json:"records"`
		}
		if err := json.Unmarshal(arguments, &input); err != nil || len(input.Records) == 0 {
			return 1
		}
		return int64((len(input.Records) + _bulkRecordsPerRateUnit - 1) / _bulkRecordsPerRateUnit)
	case "batch_update_support_conversations":
		var input struct {
			ConversationIDs []string `json:"conversation_ids"`
		}
		if err := json.Unmarshal(arguments, &input); err != nil || len(input.ConversationIDs) == 0 {
			return 1
		}
		return int64((len(input.ConversationIDs) + _bulkRecordsPerRateUnit - 1) / _bulkRecordsPerRateUnit)
	default:
		return 1
	}
}
