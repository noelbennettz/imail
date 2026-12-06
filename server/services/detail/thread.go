package detail

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/utils/context"
	"github.com/noelbennettz/imail/utils/errors"
)

var threadSubjectPrefix = regexp.MustCompile(`^(?i)((re|fwd|fw|aw|wg|回复|回覆|答复|轉寄|转发)\s*:\s*)+`)

// NormalizeThreadSubject mirrors the list view's subject-based grouping so the
// detail page can collect every message that belongs to the same conversation.
func NormalizeThreadSubject(subject string) string {
	subject = threadSubjectPrefix.ReplaceAllString(strings.TrimSpace(subject), "")
	return strings.ToLower(strings.TrimSpace(subject))
}

type threadCandidate struct {
	ID      int    `xorm:"id"`
	Subject string `xorm:"subject"`
	Status  int    `xorm:"status"`
	MsgID   string `xorm:"msg_id"`
}

// referenceThreadIDs collects every message in the mailbox that belongs to the
// same chain as the anchor: the anchor's own Message-ID, plus anything whose
// stored References mention it. It returns the root id (the oldest reference, so
// a thread that was answered under a new subject still joins up) and the ids
// that belong to it.
func referenceThreadIDs(ctx *context.Context, anchorID int) (root string, ids map[int]bool) {
	ids = map[int]bool{}
	var anchor struct {
		MsgID string `xorm:"msg_id"`
		Refs  string `xorm:"thread_refs"`
	}
	if has, err := db.Instance.Table("email").Where("id = ?", anchorID).Get(&anchor); err != nil || !has {
		return "", ids
	}

	var chain []string
	if anchor.Refs != "" {
		_ = json.Unmarshal([]byte(anchor.Refs), &chain)
	}
	root = anchor.MsgID
	if len(chain) > 0 {
		root = chain[0]
	}
	if root == "" {
		return "", ids
	}

	needle := "%" + escapeLike(root) + "%"
	// The matching is done in Go as well: a LIKE over the JSON column can match
	// a longer id that merely contains this one, and a false join is worse than
	// a slower query.
	var rows []struct {
		ID   int    `xorm:"id"`
		Msg  string `xorm:"msg_id"`
		Refs string `xorm:"thread_refs"`
	}
	query := `SELECT e.id, e.msg_id, e.thread_refs FROM email e
		JOIN user_email ue ON e.id = ue.email_id
		WHERE ue.user_id = ? AND (e.msg_id = ? OR e.thread_refs LIKE ?)`
	if err := db.Instance.SQL(query, ctx.UserID, root, needle).Find(&rows); err != nil {
		return root, ids
	}
	for _, row := range rows {
		if row.Msg == root {
			ids[row.ID] = true
			continue
		}
		var refs []string
		if json.Unmarshal([]byte(row.Refs), &refs) != nil {
			continue
		}
		for _, ref := range refs {
			if ref == root {
				ids[row.ID] = true
				break
			}
		}
	}
	return root, ids
}

// GetEmailThread returns a page of messages in the conversation that contains
// the requested email. Messages are ordered oldest first. total is the full
// conversation size so the client can decide whether to request another page.
func GetEmailThread(ctx *context.Context, id int, markRead bool, offset, limit int) ([]*response.EmailResponseData, int, error) {
	anchor, err := GetEmailDetail(ctx, id, markRead)
	if err != nil {
		return nil, 0, err
	}
	base := NormalizeThreadSubject(anchor.Subject)
	if base == "" {
		return []*response.EmailResponseData{anchor}, 1, nil
	}

	var anchorStatus struct {
		Status int `xorm:"status"`
	}
	_, _ = db.Instance.Table("user_email").Where("email_id = ? AND user_id = ?", id, ctx.UserID).Get(&anchorStatus)
	includeDeleted := anchorStatus.Status == 3

	pattern := "%" + escapeLike(base) + "%"
	escapeClause := `ESCAPE '\'`
	if db.MySQL() {
		// MySQL treats a backslash inside a string literal as an escape, so the
		// escape character itself has to be written twice.
		escapeClause = `ESCAPE '\\'`
	}
	candidates := make([]threadCandidate, 0, 8)
	query := `SELECT e.id, e.subject, ue.status FROM email e
		 JOIN user_email ue ON e.id = ue.email_id
		 WHERE ue.user_id = ? AND LOWER(e.subject) LIKE LOWER(?) ` + escapeClause + `
		 ORDER BY e.id ASC`
	err = db.Instance.SQL(query, ctx.UserID, pattern).Find(&candidates)
	if err != nil {
		return nil, 0, errors.Wrap(err)
	}

	ids := make([]int, 0, len(candidates))
	seen := map[int]bool{id: true}
	ids = append(ids, id)
	_, referenceIDs := referenceThreadIDs(ctx, id)
	for candidateID := range referenceIDs {
		if seen[candidateID] {
			continue
		}
		seen[candidateID] = true
		ids = append(ids, candidateID)
	}
	for _, candidate := range candidates {
		if !includeDeleted && candidate.Status == 3 {
			continue
		}
		if NormalizeThreadSubject(candidate.Subject) != base {
			continue
		}
		if seen[candidate.ID] {
			continue
		}
		seen[candidate.ID] = true
		ids = append(ids, candidate.ID)
	}
	sort.Ints(ids)

	total := len(ids)
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 5
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}

	messages := make([]*response.EmailResponseData, 0, end-offset)
	for _, messageID := range ids[offset:end] {
		if messageID == id {
			messages = append(messages, anchor)
			continue
		}
		message, detailErr := GetEmailDetail(ctx, messageID, markRead)
		if detailErr != nil {
			continue
		}
		messages = append(messages, message)
	}
	return messages, total, nil
}

func escapeLike(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `%`, `\%`)
	value = strings.ReplaceAll(value, `_`, `\_`)
	return value
}
