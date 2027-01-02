package repo

import (
	"context"
	"time"

	"strata/app/ai/internal/ai/model"
	"strata/pkg/dbx"
)

// InsertToolCall 写入一条工具调用审计记录。 | InsertToolCall inserts a tool call audit record.
func (r *Repo) InsertToolCall(ctx context.Context, q dbx.Querier, call *model.ToolCall) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	call.ID = id
	if call.CreateTime.IsZero() {
		call.CreateTime = time.Now()
	}
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO ai_tool_call (id, tool_name, actor_user_id, actor_username, source, source_ref,
			args_summary, result_summary, status, http_status, duration_ms, error_msg, trace_id, create_time)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		call.ID, call.ToolName, call.ActorUserID, argOrNilStr(nullableStr(call.ActorUsername)),
		call.Source, argOrNilStr(nullableStr(call.SourceRef)),
		argOrNilStr(nullableStr(call.ArgsSummary)), argOrNilStr(nullableStr(call.ResultSummary)),
		call.Status, call.HTTPStatus, call.DurationMs, argOrNilStr(nullableStr(call.ErrorMsg)),
		argOrNilStr(nullableStr(call.TraceID)), call.CreateTime); err != nil {
		return wrapErr(err)
	}
	return nil
}
