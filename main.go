package main

import (
	"fmt"
	"time"

	"github.com/aq35/go-soft-delete-graveyard/hard_delete_archive"
	"github.com/aq35/go-soft-delete-graveyard/soft_delete"
)

func main() {
	runSoftDelete()
	fmt.Println()
	runHardDeleteArchive()
}

func runSoftDelete() {
	fmt.Println("==================== soft_delete（DeletedAt 論理削除） ====================")
	db := soft_delete.New()

	// 1. ユーザー登録
	alice, _ := db.CreateUser("alice@example.com", "Alice")
	bob, _ := db.CreateUser("bob@example.com", "Bob")
	fmt.Println("[登録]", alice, bob)
	if _, err := db.CreateUser("alice@example.com", "Alice2"); err != nil {
		fmt.Println("[重複登録] ->", err)
	}

	// 2. 記事投稿
	p1, _ := db.CreatePost(alice.ID, "Aliceの初投稿")
	p2, _ := db.CreatePost(alice.ID, "Aliceの2本目")
	p3, _ := db.CreatePost(bob.ID, "Bobの日記")
	fmt.Println("[投稿]", p1, p2, p3)

	// 3. ユーザー退会
	if err := db.DeleteUser(alice.ID); err != nil {
		fmt.Println("[退会] error:", err)
	}
	fmt.Println("[退会] Alice を論理削除しました")

	// 4. 退会後の状態
	fmt.Println("  現役ユーザー:", db.ListUsers())
	fmt.Println("  退会ユーザー:", fmtSoftUsers(db.ListDeletedUsers()))
	fmt.Println("  公開中の記事:", db.ListPosts())
	fmt.Println("  削除済み記事:", fmtSoftPosts(db.ListDeletedPosts()))
	if _, err := db.FindUserByEmail("alice@example.com"); err != nil {
		fmt.Println("  Emailで検索(alice) ->", err)
	}
	if _, err := db.CreatePost(alice.ID, "退会後の投稿"); err != nil {
		fmt.Println("  退会者が投稿 ->", err)
	}

	// 5. 同じ Email で再登録（論理削除の墓場問題）
	if _, err := db.CreateUser("alice@example.com", "Alice (again)"); err != nil {
		fmt.Println("[再登録] ->", err)
	}
	fmt.Printf("  テーブル内の全行数: users=%d（うち退会 %d）, posts=%d（うち削除 %d）\n",
		len(db.Users), len(db.ListDeletedUsers()), len(db.Posts), len(db.ListDeletedPosts()))
}

func runHardDeleteArchive() {
	fmt.Println("============== hard_delete_archive（物理削除 ＋ 退会テーブル分離） ==============")
	db := hard_delete_archive.New()

	// 1. ユーザー登録
	alice, _ := db.CreateUser("alice@example.com", "Alice")
	bob, _ := db.CreateUser("bob@example.com", "Bob")
	fmt.Println("[登録]", alice, bob)
	if _, err := db.CreateUser("alice@example.com", "Alice2"); err != nil {
		fmt.Println("[重複登録] ->", err)
	}

	// 2. 記事投稿
	p1, _ := db.CreatePost(alice.ID, "Aliceの初投稿")
	p2, _ := db.CreatePost(alice.ID, "Aliceの2本目")
	p3, _ := db.CreatePost(bob.ID, "Bobの日記")
	fmt.Println("[投稿]", p1, p2, p3)

	// 3. ユーザー退会
	if err := db.DeleteUser(alice.ID); err != nil {
		fmt.Println("[退会] error:", err)
	}
	fmt.Println("[退会] Alice を ActiveUsers から物理削除し、DeletedUsers へ移動しました")

	// 4. 退会後の状態
	fmt.Println("  ActiveUsers :", db.ListUsers())
	fmt.Println("  DeletedUsers:", fmtHardUsers(db.ListDeletedUsers()))
	fmt.Println("  ActivePosts :", db.ListPosts())
	fmt.Println("  DeletedPosts:", fmtHardPosts(db.ListDeletedPosts()))
	if _, err := db.FindUserByEmail("alice@example.com"); err != nil {
		fmt.Println("  Emailで検索(alice) ->", err)
	}
	if _, err := db.CreatePost(alice.ID, "退会後の投稿"); err != nil {
		fmt.Println("  退会者が投稿 ->", err)
	}

	// 5. 同じ Email で再登録（現役テーブルにいないので登録できる）
	if again, err := db.CreateUser("alice@example.com", "Alice (again)"); err == nil {
		fmt.Println("[再登録] OK ->", again)
	}
	fmt.Printf("  ActiveUsers=%d, DeletedUsers=%d, ActivePosts=%d, DeletedPosts=%d\n",
		len(db.ActiveUsers), len(db.DeletedUsers), len(db.ActivePosts), len(db.DeletedPosts))
}

// --- 表示用ヘルパー（*time.Time をそのまま出すとアドレスになるため） ---

const layout = time.DateTime

func fmtSoftUsers(us []soft_delete.User) []string {
	out := []string{}
	for _, u := range us {
		out = append(out, fmt.Sprintf("{%d %s %s deleted_at=%s}", u.ID, u.Email, u.Name, u.DeletedAt.Format(layout)))
	}
	return out
}

func fmtSoftPosts(ps []soft_delete.Post) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, fmt.Sprintf("{%d user=%d %s deleted_at=%s}", p.ID, p.UserID, p.Title, p.DeletedAt.Format(layout)))
	}
	return out
}

func fmtHardUsers(us []hard_delete_archive.DeletedUser) []string {
	out := []string{}
	for _, u := range us {
		out = append(out, fmt.Sprintf("{%d %s %s deleted_at=%s}", u.ID, u.Email, u.Name, u.DeletedAt.Format(layout)))
	}
	return out
}

func fmtHardPosts(ps []hard_delete_archive.DeletedPost) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, fmt.Sprintf("{%d user=%d %s deleted_at=%s}", p.ID, p.UserID, p.Title, p.DeletedAt.Format(layout)))
	}
	return out
}
