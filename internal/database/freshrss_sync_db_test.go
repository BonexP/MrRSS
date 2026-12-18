package database

import (
	"path/filepath"
	"testing"
)

func newSyncQueueTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := NewDB(filepath.Join(t.TempDir(), "sync-queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func pendingSyncActions(t *testing.T, db *DB) []SyncAction {
	t.Helper()
	items, err := db.GetPendingSyncChanges(100)
	if err != nil {
		t.Fatal(err)
	}
	actions := make([]SyncAction, 0, len(items))
	for _, item := range items {
		actions = append(actions, item.Action)
	}
	return actions
}

func TestEnqueueSyncChangeKeepsLatestPendingFavorite(t *testing.T) {
	db := newSyncQueueTestDB(t)
	const articleID int64 = 7
	url := "https://example.test/article"

	if err := db.EnqueueSyncChange(articleID, url, SyncActionStar); err != nil {
		t.Fatal(err)
	}
	initial, err := db.GetPendingSyncChanges(10)
	if err != nil || len(initial) != 1 {
		t.Fatalf("initial pending = %v, %v", initial, err)
	}
	if err := db.MarkSynced([]int64{initial[0].ID}); err != nil {
		t.Fatal(err)
	}

	// A rapid Star -> Unstar -> Star sequence must leave only the final intent.
	if err := db.EnqueueSyncChange(articleID, url, SyncActionUnstar); err != nil {
		t.Fatal(err)
	}
	if err := db.EnqueueSyncChange(articleID, url, SyncActionStar); err != nil {
		t.Fatal(err)
	}
	actions := pendingSyncActions(t, db)
	if len(actions) != 1 || actions[0] != SyncActionStar {
		t.Fatalf("pending favorite actions = %v, want [star]", actions)
	}

	var synced int
	if err := db.QueryRow(`SELECT COUNT(*) FROM freshrss_sync_queue WHERE synced_at IS NOT NULL`).Scan(&synced); err != nil {
		t.Fatal(err)
	}
	if synced != 1 {
		t.Fatalf("synced history rows = %d, want 1", synced)
	}
}

func TestEnqueueSyncChangeKeepsLatestPendingReadState(t *testing.T) {
	db := newSyncQueueTestDB(t)
	const articleID int64 = 9
	url := "https://example.test/article"

	for _, action := range []SyncAction{SyncActionMarkRead, SyncActionMarkUnread, SyncActionMarkRead} {
		if err := db.EnqueueSyncChange(articleID, url, action); err != nil {
			t.Fatal(err)
		}
	}
	actions := pendingSyncActions(t, db)
	if len(actions) != 1 || actions[0] != SyncActionMarkRead {
		t.Fatalf("pending read actions = %v, want [mark_read]", actions)
	}

	// Other state families and other articles must not be collapsed together.
	if err := db.EnqueueSyncChange(articleID, url, SyncActionStar); err != nil {
		t.Fatal(err)
	}
	if err := db.EnqueueSyncChange(articleID+1, url, SyncActionStar); err != nil {
		t.Fatal(err)
	}
	counts := make(map[SyncAction]int)
	for _, action := range pendingSyncActions(t, db) {
		counts[action]++
	}
	if counts[SyncActionMarkRead] != 1 || counts[SyncActionStar] != 2 || len(counts) != 2 {
		t.Fatalf("pending action counts = %v, want mark_read=1 star=2", counts)
	}
}
