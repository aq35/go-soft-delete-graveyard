package soft_delete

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

	if err := db.DeleteUser(alice.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteUser(alice.ID); !errors.Is(err, ErrUserDeleted) {
		t.Fatalf("want ErrUserDeleted, got %v", err)
	}

	if got := db.ListUsers(); len(got) != 1 || got[0].ID != bob.ID {
		t.Fatalf("ListUsers = %v", got)
	}
	if got := db.ListDeletedUsers(); len(got) != 1 || !got[0].DeletedAt.Equal(fixed) {
		t.Fatalf("ListDeletedUsers = %v", got)
	}
	if _, err := db.FindUserByEmail("alice@example.com"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("FindUserByEmail on deleted user: %v", err)
	}
	if got := db.ListPosts(); len(got) != 1 || got[0].UserID != bob.ID {
		t.Fatalf("ListPosts = %v", got)
	}
	if got := db.ListDeletedPosts(); len(got) != 1 || !got[0].DeletedAt.Equal(fixed) {
		t.Fatalf("ListDeletedPosts = %v", got)
	}
	if _, err := db.CreatePost(alice.ID, "after"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("CreatePost by deleted user: %v", err)
	}

	// 論理削除では退会者の Email が UNIQUE を占有し続ける
	if _, err := db.CreateUser("alice@example.com", "again"); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("re-register: want ErrEmailTaken, got %v", err)
	}
	// 行は消えていない
	if len(db.Users) != 2 || len(db.Posts) != 2 {
		t.Fatalf("rows: users=%d posts=%d", len(db.Users), len(db.Posts))
	}
}

func TestReturnedValuesAreCopies(t *testing.T) {
	db := New()
	u, _ := db.CreateUser("a@example.com", "A")
	db.DeleteUser(u.ID)
	got := db.ListDeletedUsers()[0]
	*got.DeletedAt = time.Time{}
	if db.Users[0].DeletedAt.IsZero() {
		t.Fatal("caller could mutate internal DeletedAt")
	}
}
