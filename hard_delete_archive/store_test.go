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
	if len(db.ActivePosts) != 1 || db.ActivePosts[0].UserID != bob.ID {
		t.Fatalf("ActivePosts = %v", db.ActivePosts)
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

	// 退会者の Email は現役テーブルにいないので再登録できる。ID は再利用しない。
	again, err := db.CreateUser("alice@example.com", "again")
	if err != nil {
		t.Fatalf("re-register: %v", err)
	}
	if again.ID == alice.ID {
		t.Fatalf("ID reused: %d", again.ID)
	}
	if got := db.ListPostsByUser(again.ID); len(got) != 0 {
		t.Fatalf("new account inherited posts: %v", got)
	}
}
