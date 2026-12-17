package tenancy

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed assistant_v7.sql
var schemaV7 string

// AssistantInput is only configuration metadata. Neither mode starts a
// provider, schedules a task, sends a message, or approves an order.
type AssistantInput struct {
	Name         string `json:"nombre"`
	Tone         string `json:"tono"`
	Instructions string `json:"instrucciones"`
	Mode         string `json:"modo"`
}

type AssistantSettings struct {
	AssistantInput
	UpdatedAt int64 `json:"actualizado_en"`
}

func defaultAssistant() AssistantSettings {
	return AssistantSettings{AssistantInput: AssistantInput{
		Name: "Asistente", Tone: "Claro y cordial", Mode: "manual",
	}}
}

func assistantTextValid(s string, minimum, maximum int, multiline bool) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) < minimum || utf8.RuneCountInString(s) > maximum {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\r' || r == '\t'))
	}) < 0
}

func validateAssistant(in AssistantInput) (AssistantInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Tone = strings.TrimSpace(in.Tone)
	in.Instructions = strings.TrimSpace(in.Instructions)
	if !assistantTextValid(in.Name, 1, 80, false) || !assistantTextValid(in.Tone, 1, 200, false) ||
		!assistantTextValid(in.Instructions, 0, 4000, true) || (in.Mode != "manual" && in.Mode != "off") {
		return AssistantInput{}, ErrOperationInvalid
	}
	return in, nil
}

func (r *Registry) GetAssistant(ctx context.Context, userID, workspaceID string) (AssistantSettings, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return AssistantSettings{}, err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, false); err != nil {
		return AssistantSettings{}, err
	}
	var out AssistantSettings
	err = tx.QueryRowContext(ctx, `SELECT display_name,tone,instructions,mode,updated_at FROM saas_assistant_settings WHERE workspace_id=?`, workspaceID).
		Scan(&out.Name, &out.Tone, &out.Instructions, &out.Mode, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		out = defaultAssistant()
		err = nil
	}
	if err != nil {
		return AssistantSettings{}, err
	}
	if err = tx.Commit(); err != nil {
		return AssistantSettings{}, err
	}
	return out, nil
}

func (r *Registry) SaveAssistant(ctx context.Context, userID, workspaceID string, in AssistantInput) (AssistantSettings, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return AssistantSettings{}, err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, true); err != nil {
		return AssistantSettings{}, err
	}
	in, err = validateAssistant(in)
	if err != nil {
		return AssistantSettings{}, err
	}
	out := AssistantSettings{AssistantInput: in, UpdatedAt: time.Now().Unix()}
	_, err = tx.ExecContext(ctx, `INSERT INTO saas_assistant_settings(workspace_id,display_name,tone,instructions,mode,updated_at)
    VALUES(?,?,?,?,?,?) ON CONFLICT(workspace_id) DO UPDATE SET display_name=excluded.display_name,tone=excluded.tone,
    instructions=excluded.instructions,mode=excluded.mode,updated_at=excluded.updated_at`,
		workspaceID, out.Name, out.Tone, out.Instructions, out.Mode, out.UpdatedAt)
	if err != nil {
		return AssistantSettings{}, err
	}
	if err = tx.Commit(); err != nil {
		return AssistantSettings{}, err
	}
	return out, nil
}
