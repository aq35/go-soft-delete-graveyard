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
		fmt.Println("[現役同士の重複登録] ->", err)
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
	fmt.Println("  GetAllActivePosts :", db.GetAllActivePosts())
	if _, err := db.CreatePost(alice.ID, "退会後の投稿"); err != nil {
		fmt.Println("  退会者が投稿 ->", err)
	}

	// 4. 出戻り再登録 → 投稿 → 再退会 → 再々登録
	alice2, err := db.CreateUser("alice@example.com", "Alice (2回目)")
	fmt.Println("[出戻り再登録]", alice2, err)
	db.CreatePost(alice2.ID, "Alice、帰ってきました")
	db.DeleteUser(alice2.ID)
	alice3, err := db.CreateUser("alice@example.com", "Alice (3回目)")
	fmt.Println("[再退会→再々登録]", alice3, err)
	found, _ := db.FindUserByEmail("alice@example.com")
	fmt.Println("  FindUserByEmail(alice):", found)

	// 5. 管理画面
	fmt.Println("[管理画面]")
	fmt.Println("  CountActiveUsers :", db.CountActiveUsers())
	fmt.Println("  GetWithdrawnUsers:", fmtSoftUsers(db.GetWithdrawnUsers()))
	fmt.Println("  GetAllActivePosts:", db.GetAllActivePosts())
	fmt.Printf("  テーブル内の全行数: users=%d（うち退会 %d）, posts=%d（うち削除 %d）\n",
		len(db.Users), len(db.GetWithdrawnUsers()), len(db.Posts), len(db.ListDeletedPosts()))
}

func runHardDeleteArchive() {
	fmt.Println("============== hard_delete_archive（物理削除 ＋ 退会テーブル分離） ==============")
	db := hard_delete_archive.New()

	// 1. ユーザー登録
	alice, _ := db.CreateUser("alice@example.com", "Alice")
	bob, _ := db.CreateUser("bob@example.com", "Bob")
	fmt.Println("[登録]", alice, bob)
	if _, err := db.CreateUser("alice@example.com", "Alice2"); err != nil {
		fmt.Println("[現役同士の重複登録] ->", err)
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
	fmt.Println("  GetAllActivePosts :", db.GetAllActivePosts())
	if _, err := db.CreatePost(alice.ID, "退会後の投稿"); err != nil {
		fmt.Println("  退会者が投稿 ->", err)
	}

	// 4. 出戻り再登録 → 投稿 → 再退会 → 再々登録
	alice2, err := db.CreateUser("alice@example.com", "Alice (2回目)")
	fmt.Println("[出戻り再登録]", alice2, err)
	db.CreatePost(alice2.ID, "Alice、帰ってきました")
	db.DeleteUser(alice2.ID)
	alice3, err := db.CreateUser("alice@example.com", "Alice (3回目)")
	fmt.Println("[再退会→再々登録]", alice3, err)
	found, _ := db.FindUserByEmail("alice@example.com")
	fmt.Println("  FindUserByEmail(alice):", found)

	// 5. 管理画面
	fmt.Println("[管理画面]")
	fmt.Println("  CountActiveUsers :", db.CountActiveUsers())
	fmt.Println("  GetWithdrawnUsers:", fmtHardUsers(db.GetWithdrawnUsers()))
	fmt.Println("  GetAllActivePosts:", db.GetAllActivePosts())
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

func fmtHardUsers(us []hard_delete_archive.DeletedUser) []string {
	out := []string{}
	for _, u := range us {
		out = append(out, fmt.Sprintf("{%d %s %s deleted_at=%s}", u.ID, u.Email, u.Name, u.DeletedAt.Format(layout)))
	}
	return out
}
