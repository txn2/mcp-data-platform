package notifyqueue

import (
	"context"
	"errors"
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

func TestUnreadAmong(t *testing.T) {
	store, mock, done := newMockQueueStore(t)
	defer done()
	got, err := store.UnreadAmong(context.Background(), "a@b.io", nil)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("no ids asks nothing: %v, %v", got, err)
	}
	mock.ExpectQuery(regexp.QuoteMeta(`recipient = $1 AND read_at IS NULL AND id = ANY($2)`)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(2)))
	got, err = store.UnreadAmong(context.Background(), "a@b.io", []int64{1, 2})
	if err != nil || !got[2] || got[1] {
		t.Fatalf("UnreadAmong = %v, %v", got, err)
	}
	mock.ExpectQuery("SELECT id").WillReturnError(errors.New("boom"))
	if _, err := store.UnreadAmong(context.Background(), "a@b.io", []int64{1}); err == nil {
		t.Error("expected an error")
	}
	mock.ExpectQuery("SELECT id").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("x"))
	if _, err := store.UnreadAmong(context.Background(), "a@b.io", []int64{1}); err == nil {
		t.Error("expected a scan error")
	}
}

func TestMarkRead(t *testing.T) {
	store, mock, done := newMockQueueStore(t)
	defer done()
	mock.ExpectExec(regexp.QuoteMeta(`WHERE recipient = $1 AND read_at IS NULL AND id = ANY($2)`)).
		WillReturnResult(sqlmock.NewResult(0, 2))
	if n, err := store.MarkRead(context.Background(), "a@b.io", []int64{1, 2}); err != nil || n != 2 {
		t.Fatalf("MarkRead(ids) = %d, %v", n, err)
	}
	mock.ExpectExec(`read_at IS NULL$`).WithArgs("a@b.io").WillReturnResult(sqlmock.NewResult(0, 5))
	if n, err := store.MarkRead(context.Background(), "a@b.io", nil); err != nil || n != 5 {
		t.Fatalf("MarkRead(all) = %d, %v", n, err)
	}
	mock.ExpectExec("UPDATE notifications").WillReturnError(errors.New("boom"))
	if _, err := store.MarkRead(context.Background(), "a@b.io", nil); err == nil {
		t.Error("expected an error")
	}
	mock.ExpectExec("UPDATE notifications").WillReturnResult(sqlmock.NewErrorResult(errors.New("no count")))
	if _, err := store.MarkRead(context.Background(), "a@b.io", nil); err == nil {
		t.Error("expected a rows-affected error")
	}
}

func TestRetractEvent(t *testing.T) {
	store, mock, done := newMockQueueStore(t)
	defer done()
	if err := store.RetractEvent(context.Background(), ""); err != nil {
		t.Fatalf("an empty id retracts nothing: %v", err)
	}
	mock.ExpectExec(regexp.QuoteMeta(`SET status = CASE WHEN status = $2 THEN $3 ELSE status END`)).
		WithArgs("evt_1", notification.StatusPending, notification.StatusInbox).WillReturnResult(sqlmock.NewResult(0, 2))
	if err := store.RetractEvent(context.Background(), "evt_1"); err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec("UPDATE").WillReturnError(errors.New("boom"))
	if err := store.RetractEvent(context.Background(), "evt_1"); err == nil {
		t.Error("expected an error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

func TestMarkReadAbout(t *testing.T) {
	store, mock, done := newMockQueueStore(t)
	defer done()
	if n, err := store.MarkReadAbout(context.Background(), "a@b.io", ""); err != nil || n != 0 {
		t.Fatalf("no item marks nothing: %d %v", n, err)
	}
	mock.ExpectExec(regexp.QuoteMeta(`WHERE recipient = $1 AND read_at IS NULL AND payload ->> 'item_id' = $2`)).
		WithArgs("a@b.io", "thr_1").WillReturnResult(sqlmock.NewResult(0, 2))
	if n, err := store.MarkReadAbout(context.Background(), "a@b.io", "thr_1"); err != nil || n != 2 {
		t.Fatalf("MarkReadAbout = %d, %v", n, err)
	}
	mock.ExpectExec("UPDATE").WillReturnError(errors.New("boom"))
	if _, err := store.MarkReadAbout(context.Background(), "a@b.io", "thr_1"); err == nil {
		t.Error("expected an error")
	}
	mock.ExpectExec("UPDATE").WillReturnResult(sqlmock.NewErrorResult(errors.New("no count")))
	if _, err := store.MarkReadAbout(context.Background(), "a@b.io", "thr_1"); err == nil {
		t.Error("expected a rows-affected error")
	}
}

func TestHistoryWhereUnread(t *testing.T) {
	clause, args := historyWhere(context.Background(), notification.HistoryFilter{Recipient: "a@b.io", Unread: true})
	if clause != " WHERE recipient = $1 AND read_at IS NULL" || len(args) != 1 {
		t.Errorf("clause = %q args = %v", clause, args)
	}
	clause, _ = historyWhere(context.Background(), notification.HistoryFilter{Recipient: "a@b.io", Inbox: true})
	if clause != " WHERE recipient = $1 AND visible_at <= NOW()" {
		t.Errorf("Inbox clause = %q", clause)
	}
	clause, _ = historyWhere(context.Background(), notification.HistoryFilter{Emails: true})
	if clause != " WHERE status <> 'inbox'" {
		t.Errorf("Emails clause = %q", clause)
	}
	clause, args = historyWhere(context.Background(), notification.HistoryFilter{Recipient: "a@b.io", ExceptKinds: []string{"comment", "mention"}})
	if clause != " WHERE recipient = $1 AND COALESCE(payload->>'kind', '') <> ALL($2)" || len(args) != 2 {
		t.Errorf("ExceptKinds clause = %q args = %v", clause, args)
	}
}

func TestDropPending(t *testing.T) {
	store, mock, done := newMockQueueStore(t)
	defer done()
	if n, err := store.DropPending(context.Background(), "", "apr_1"); err != nil || n != 0 {
		t.Fatalf("no kind drops nothing: %d %v", n, err)
	}
	mock.ExpectExec(regexp.QuoteMeta(`WHERE status = $1 AND payload ->> 'kind' = $2 AND payload ->> 'item_id' = $3`)).
		WithArgs(notification.StatusPending, notification.KindApprovalRequest, "apr_1", notification.StatusInbox).WillReturnResult(sqlmock.NewResult(0, 2))
	n, err := store.DropPending(context.Background(), notification.KindApprovalRequest, "apr_1")
	if err != nil || n != 2 {
		t.Fatalf("DropPending = %d, %v", n, err)
	}
	mock.ExpectExec("UPDATE").WillReturnError(errors.New("boom"))
	if _, err := store.DropPending(context.Background(), notification.KindApprovalRequest, "apr_1"); err == nil {
		t.Error("expected an error")
	}
	mock.ExpectExec("UPDATE").WillReturnResult(sqlmock.NewErrorResult(errors.New("no count")))
	if _, err := store.DropPending(context.Background(), notification.KindApprovalRequest, "apr_1"); err == nil {
		t.Error("expected an error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

func TestWithdrawStatus(t *testing.T) {
	store, mock, done := newMockQueueStore(t)
	defer done()
	if n, err := store.WithdrawStatus(context.Background(), ""); err != nil || n != 0 {
		t.Fatalf("no event withdraws nothing: %d %v", n, err)
	}
	mock.ExpectExec(regexp.QuoteMeta(`payload ->> 'event_id' = $1 AND payload ->> 'kind' = ANY($2)`)).
		WithArgs("evt_1", pq.Array([]string{notification.KindThreadStatus, notification.KindValidationRequest, notification.KindValidationAnswer, notification.KindInsightDecision}), notification.StatusPending, notification.StatusInbox).
		WillReturnResult(sqlmock.NewResult(0, 3))
	n, err := store.WithdrawStatus(context.Background(), "evt_1")
	if err != nil || n != 3 {
		t.Fatalf("WithdrawStatus = %d, %v", n, err)
	}
	mock.ExpectExec("DELETE").WillReturnError(errors.New("boom"))
	if _, err := store.WithdrawStatus(context.Background(), "evt_1"); err == nil {
		t.Error("expected an error")
	}
	mock.ExpectExec("DELETE").WillReturnResult(sqlmock.NewErrorResult(errors.New("no count")))
	if _, err := store.WithdrawStatus(context.Background(), "evt_1"); err == nil {
		t.Error("expected an error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}
