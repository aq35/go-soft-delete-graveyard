package soft_delete

import (
	"errors"
	"testing"
	"time"
)

// countByScan は activeUserCount の正解を全件スキャンで数える（カウンタの検算用）。
func countByScan(db *DB) int {
	n := 0
	for _, u := range db.Users {
		if u.DeletedAt == nil {
			n++
		}
	}
	return n
}

func assertCounter(t *testing.T, db *DB) {
	t.Helper()
	if got, want := db.CountActiveUsers(), countByScan(db); got != want {
		t.Fatalf("CountActiveUsers = %d, but scan says %d (counter drifted)", got, want)
	}
}

func TestRegisterPostWithdraw(t *testing.T) {
	db := New()
	fixed := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	db.SetClock(func() time.Time { return fixed })

	alice, err := db.CreateUser("alice@example.com", "Alice")
	if err != nil {
		t.Fatal(err)
	}
	bob, _ := db.CreateUser("bob@example.com", "Bob")
	if _, err := db.CreateUser("alice@example.com", "dup"); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("want ErrEmailTaken, got %v", err)
	}
	assertCounter(t, db)

	db.CreatePost(alice.ID, "a1")
	db.CreatePost(bob.ID, "b1")

	if err := db.DeleteUser(alice.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteUser(alice.ID); !errors.Is(err, ErrUserDeleted) {
		t.Fatalf("want ErrUserDeleted, got %v", err)
	}
	assertCounter(t, db)

	if got := db.ListUsers(); len(got) != 1 || got[0].ID != bob.ID {
		t.Fatalf("ListUsers = %v", got)
	}
	if _, err := db.FindUserByEmail("alice@example.com"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("FindUserByEmail on deleted user: %v", err)
	}
	if got := db.GetAllActivePosts(); len(got) != 1 || got[0].UserID != bob.ID {
		t.Fatalf("GetAllActivePosts = %v", got)
	}
	if got := db.ListDeletedPosts(); len(got) != 1 || !got[0].DeletedAt.Equal(fixed) {
		t.Fatalf("ListDeletedPosts = %v", got)
	}
	if _, err := db.CreatePost(alice.ID, "after"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("CreatePost by deleted user: %v", err)
	}
}

// 要件1: 出戻り再登録
func TestReRegisterAfterWithdraw(t *testing.T) {
	db := New()
	a1, _ := db.CreateUser("alice@example.com", "Alice")
	db.DeleteUser(a1.ID)

	a2, err := db.CreateUser("alice@example.com", "Alice2")
	if err != nil {
		t.Fatalf("re-register: %v", err)
	}
	if a2.ID == a1.ID {
		t.Fatal("ID reused")
	}
	// 現役同士の重複はエラー
	if _, err := db.CreateUser("alice@example.com", "dup"); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("want ErrEmailTaken, got %v", err)
	}
	// 検索は現役の行を返す（同じ Email の墓場の行ではなく）
	if got, _ := db.FindUserByEmail("alice@example.com"); got.ID != a2.ID {
		t.Fatalf("FindUserByEmail = %v, want ID %d", got, a2.ID)
	}

	// 再退会 → 再々登録。退会履歴は2行になる
	db.DeleteUser(a2.ID)
	if _, err := db.CreateUser("alice@example.com", "Alice3"); err != nil {
		t.Fatal(err)
	}
	if got := db.GetWithdrawnUsers(); len(got) != 2 {
		t.Fatalf("GetWithdrawnUsers = %v", got)
	}
	if len(db.Users) != 3 { // 同じ Email の行が3行並んでいる
		t.Fatalf("rows = %d", len(db.Users))
	}
	assertCounter(t, db)
}

// 要件2: 記事の DeletedAt が付いていなくても、投稿者が退会済みなら隠す
func TestPostsOfWithdrawnUserHiddenEvenIfCascadeMissed(t *testing.T) {
	db := New()
	a, _ := db.CreateUser("alice@example.com", "Alice")
	db.CreatePost(a.ID, "a1")

	// 退会処理が users だけ更新して途中で落ちた状態を再現する
	now := time.Now()
	db.Users[0].DeletedAt = &now

	if got := db.GetAllActivePosts(); len(got) != 0 {
		t.Fatalf("withdrawn user's post leaked: %v", got)
	}
	if got := db.ListPostsByUser(a.ID); len(got) != 0 {
		t.Fatalf("withdrawn user's post leaked: %v", got)
	}
	// そして、同じ手作業はカウンタをずらす
	if db.CountActiveUsers() == countByScan(db) {
		t.Fatal("expected counter drift after bypassing DeleteUser")
	}
}

// 要件3: 退会日時の監査
func TestGetWithdrawnUsers(t *testing.T) {
	db := New()
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	db.SetClock(func() time.Time { return t1 })
	a, _ := db.CreateUser("alice@example.com", "Alice")
	db.CreateUser("bob@example.com", "Bob")
	db.DeleteUser(a.ID)

	got := db.GetWithdrawnUsers()
	if len(got) != 1 || got[0].ID != a.ID || !got[0].DeletedAt.Equal(t1) {
		t.Fatalf("GetWithdrawnUsers = %v", got)
	}
	if db.CountActiveUsers() != 1 {
		t.Fatalf("CountActiveUsers = %d", db.CountActiveUsers())
	}
}

func TestReturnedValuesAreCopies(t *testing.T) {
	db := New()
	u, _ := db.CreateUser("a@example.com", "A")
	db.DeleteUser(u.ID)
	got := db.GetWithdrawnUsers()[0]
	*got.DeletedAt = time.Time{}
	if db.Users[0].DeletedAt.IsZero() {
		t.Fatal("caller could mutate internal DeletedAt")
	}
}
