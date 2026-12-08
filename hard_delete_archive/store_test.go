package hard_delete_archive

import (
	"errors"
	"testing"
	"time"
)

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

	db.CreatePost(alice.ID, "a1")
	db.CreatePost(bob.ID, "b1")
	db.CreatePost(alice.ID, "a2")

	if err := db.DeleteUser(alice.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteUser(alice.ID); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("want ErrUserNotFound, got %v", err)
	}

	if len(db.ActiveUsers) != 1 || db.ActiveUsers[0].ID != bob.ID {
		t.Fatalf("ActiveUsers = %v", db.ActiveUsers)
	}
	if len(db.DeletedUsers) != 1 || db.DeletedUsers[0].ID != alice.ID || !db.DeletedUsers[0].DeletedAt.Equal(fixed) {
		t.Fatalf("DeletedUsers = %v", db.DeletedUsers)
	}
	if got := db.GetAllActivePosts(); len(got) != 1 || got[0].UserID != bob.ID {
		t.Fatalf("GetAllActivePosts = %v", got)
	}
	if len(db.DeletedPosts) != 2 {
		t.Fatalf("DeletedPosts = %v", db.DeletedPosts)
	}
	if _, err := db.FindUserByEmail("alice@example.com"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("FindUserByEmail on deleted user: %v", err)
	}
	if _, err := db.CreatePost(alice.ID, "after"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("CreatePost by deleted user: %v", err)
	}
}

// 要件1: 出戻り再登録
func TestReRegisterAfterWithdraw(t *testing.T) {
	db := New()
	a1, _ := db.CreateUser("alice@example.com", "Alice")
	db.CreatePost(a1.ID, "old post")
	db.DeleteUser(a1.ID)

	a2, err := db.CreateUser("alice@example.com", "Alice2")
	if err != nil {
		t.Fatalf("re-register: %v", err)
	}
	if a2.ID == a1.ID {
		t.Fatal("ID reused")
	}
	if _, err := db.CreateUser("alice@example.com", "dup"); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("want ErrEmailTaken, got %v", err)
	}
	if got := db.ListPostsByUser(a2.ID); len(got) != 0 {
		t.Fatalf("new account inherited posts: %v", got)
	}

	db.DeleteUser(a2.ID)
	if _, err := db.CreateUser("alice@example.com", "Alice3"); err != nil {
		t.Fatal(err)
	}
	if got := db.GetWithdrawnUsers(); len(got) != 2 {
		t.Fatalf("GetWithdrawnUsers = %v", got)
	}
	if db.CountActiveUsers() != 1 {
		t.Fatalf("CountActiveUsers = %d", db.CountActiveUsers())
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
