package repository

import (
	"context"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// CoverageIncidentReply is used only for local corroboration. The caller
// checks the complete code and the sequence of public messages before using
// this signal. The candidate query deliberately returns no customer profile.
type CoverageIncidentReply struct {
	TaskID          string
	TaskName        string
	CompletedAt     time.Time
	ConversationID  string
	ID              string
	SenderType      string
	MessageType     string
	SystemEventType *string
	Content         string
	Metadata        string
	CreatedAt       time.Time
}

// RelatedCoverageIncidentReplies finds bounded evidence from a completed
// incident task, including links in either direction. Start with recent task
// completions so the report lookup does not search the full message history.
func (r *SupportCoverageRepository) RelatedCoverageIncidentReplies(ctx context.Context, ws, source, code string, after, before time.Time) ([]CoverageIncidentReply, error) {
	if r.db.Dialector.Name() != "postgres" || code == "" {
		return nil, nil
	}
	var replies []CoverageIncidentReply
	err := r.db.WithContext(ctx).Raw(`
 WITH tasks AS (
   SELECT id,name,completed_at FROM pm_tasks
   WHERE workspace_id=? AND completed AND completed_at>? AND completed_at<=?
     AND strpos(regexp_replace(lower(name),'[^a-z0-9.]','','g'),?)>0
   ORDER BY completed_at,id LIMIT 6
 ), links AS (
   SELECT t.id task_id,c.id conversation_id FROM tasks t JOIN support_conversations c ON c.linked_task_id=t.id AND c.workspace_id=?
   UNION
   SELECT t.id,a.from_object_id FROM tasks t JOIN crm_associations a ON a.to_object_id=t.id
     WHERE a.workspace_id=? AND a.to_object_type='task' AND a.from_object_type='support_conversation'
   UNION
   SELECT t.id,a.to_object_id FROM tasks t JOIN crm_associations a ON a.from_object_id=t.id
     WHERE a.workspace_id=? AND a.from_object_type='task' AND a.to_object_type='support_conversation'
 ), related AS (
   SELECT t.id task_id,t.name task_name,t.completed_at,c.id conversation_id,c.workspace_id
   FROM links l JOIN tasks t ON t.id=l.task_id
   JOIN support_conversations c ON c.id=l.conversation_id AND c.workspace_id=?
   JOIN support_conversations src ON src.workspace_id=c.workspace_id AND src.id=?
   WHERE c.id<>src.id AND c.mailbox_id IS NOT DISTINCT FROM src.mailbox_id
     AND c.merged_into_id IS NULL AND c.status<>? AND `+NotSampleDataSQL("c.id")+`
   ORDER BY t.completed_at,t.id,c.id LIMIT 6
 )
 SELECT r.task_id,r.task_name,r.completed_at,r.conversation_id,m.* FROM related r
 CROSS JOIN LATERAL (
   SELECT id,sender_type,message_type,system_event_type,content,created_at,
    CASE WHEN metadata->'support_screening' IS NULL THEN '{}'::jsonb
       ELSE jsonb_build_object('support_screening',metadata->'support_screening') END AS metadata
   FROM support_messages
   WHERE workspace_id=r.workspace_id AND conversation_id=r.conversation_id
     AND NOT is_internal AND deleted_at IS NULL
     AND ((sender_type IN ('customer','user') AND message_type='reply') OR (message_type='system' AND system_event_type=?))
   ORDER BY created_at DESC,id DESC LIMIT 20
 ) m
 ORDER BY r.task_id,r.conversation_id,m.created_at,m.id`,
		ws, after, before, code, ws, ws, ws, ws, source, model.SupportConversationStatusSpam, model.SystemEventResolved).Scan(&replies).Error
	return replies, err
}
