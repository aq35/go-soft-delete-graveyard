// Package soft_delete は「すべての行に DeletedAt *time.Time を持たせる」
// 論理削除設計のインメモリDBです。
//
// 1つのテーブル（スライス）に現役データと削除済みデータが同居するため、
// 読み取り系のメソッドはすべて「DeletedAt == nil」の条件を自分で付け忘れないように
// しなければなりません。
//
// 追加要件への対応状況（＝呪い）:
//
//  1. 出戻り再登録: Email のユニーク判定を「DeletedAt == nil の行だけ」に限定する。
//     RDB なら素の UNIQUE(email) では実現できず、PostgreSQL の部分インデックス
//     `CREATE UNIQUE INDEX ... ON users(email) WHERE deleted_at IS NULL` が必要。
//     MySQL には部分インデックスが無いので、生成列やダミー値を使った小細工が要る。
//  2. 退会ユーザーの投稿非表示: 記事自身の DeletedAt に加えて、
//     「投稿者が現役であること」も JOIN で確認する（二重の条件）。
//  3. 現役ユーザー数: テーブルには墓場（退会済みの行）が溜まり続けるので、全件を数えると
//     遅くなる一方。そこでカウンタを別に持つが、書き込み経路すべてで更新し続ける義務が増える。
package soft_delete

import (
	"errors"
	"sync"
	"time"
)

var (
	ErrEmailTaken   = errors.New("soft_delete: email already used by an active user")
	ErrUserNotFound = errors.New("soft_delete: user not found")
	ErrUserDeleted  = errors.New("soft_delete: user is already deleted")
)

// User はユーザーです。DeletedAt が nil なら現役、非nilなら退会済み。
type User struct {
	ID        int
	Email     string
	Name      string
	DeletedAt *time.Time
}

// IsDeleted は論理削除済みかどうかを返します。
func (u User) IsDeleted() bool { return u.DeletedAt != nil }

// Post は記事です。DeletedAt が nil なら公開中、非nilなら削除済み。
type Post struct {
	ID        int
	UserID    int
	Title     string
	DeletedAt *time.Time
}

// IsDeleted は論理削除済みかどうかを返します。
func (p Post) IsDeleted() bool { return p.DeletedAt != nil }

// DB は users / posts の2テーブルを持つインメモリDBです。
// 現役・削除済みの区別は各行の DeletedAt でしか表現されません。
type DB struct {
	mu    sync.RWMutex
	Users []User
	Posts []Post

	// activeUserCount は CountActiveUsers を O(1) にするための非正規化カウンタ。
	// Users の内容から導出できる値を二重に持っているので、ユーザーを
	// 追加・退会・復元するすべての経路で必ず更新しなければならない。
	activeUserCount int

	nextUserID int
	nextPostID int
	now        func() time.Time
}

// New は空のDBを作ります。
func New() *DB {
	return &DB{nextUserID: 1, nextPostID: 1, now: time.Now}
}

// SetClock はテスト用に現在時刻の取得関数を差し替えます。
func (db *DB) SetClock(now func() time.Time) {
	db.mu.Lock()
	defer db.mu.Unlock()
	db.now = now
}

// ---------------------------------------------------------------------------
// Users
// ---------------------------------------------------------------------------

// CreateUser はユーザーを登録します。
// 【要件1】Email の重複は「現役ユーザーの中だけ」で判定する（部分ユニーク制約の再現）。
// 退会済みの行は残したままなので、同じ Email の行がテーブル内に複数並ぶことになる。
func (db *DB) CreateUser(email, name string) (User, error) {
	db.mu.Lock()
	defer db.mu.Unlock()

	for _, u := range db.Users { // 墓場も含めて全行を舐めたうえで…
		if u.Email == email && u.DeletedAt == nil { // …現役だけを比較する
			return User{}, ErrEmailTaken
		}
	}
	u := User{ID: db.nextUserID, Email: email, Name: name}
	db.nextUserID++
	db.Users = append(db.Users, u)
	db.activeUserCount++ // ← 忘れるとダッシュボードの数字がずれる
	return u, nil
}

// GetUser は現役ユーザーをIDで取得します。
func (db *DB) GetUser(id int) (User, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()

	for _, u := range db.Users {
		if u.ID == id && u.DeletedAt == nil { // ← 忘れると退会者が返る
			return copyUser(u), nil
		}
	}
	return User{}, ErrUserNotFound
}

// FindUserByEmail は現役ユーザーを Email で検索します。
// 出戻り再登録を許したので、同じ Email の行が「退会済み×N ＋ 現役×1」並びうる。
// DeletedAt の条件を落とすと、どの行が返るかは並び順しだいになる。
func (db *DB) FindUserByEmail(email string) (User, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()

	for _, u := range db.Users {
		if u.Email == email && u.DeletedAt == nil {
			return copyUser(u), nil
		}
	}
	return User{}, ErrUserNotFound
}

// ListUsers は現役ユーザーの一覧を返します。
func (db *DB) ListUsers() []User {
	db.mu.RLock()
	defer db.mu.RUnlock()

	out := make([]User, 0, db.activeUserCount)
	for _, u := range db.Users {
		if u.DeletedAt == nil {
			out = append(out, copyUser(u))
		}
	}
	return out
}

// CountActiveUsers は現役ユーザー数を返します。
// 【要件3】全件を数えると、墓場が増えるほど遅くなる（O(全行数)）。
// そこで非正規化カウンタを返して O(1) にしている。
func (db *DB) CountActiveUsers() int {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return db.activeUserCount
}

// GetWithdrawnUsers は監査用に、退会済みユーザーの一覧（DeletedAt＝退会日時）を返します。
// 【要件3】現役と同じテーブルから DeletedAt != nil で抜き出す。
// 同じ Email が複数回出てくることがある（退会 → 出戻り → 再退会）。
func (db *DB) GetWithdrawnUsers() []User {
	db.mu.RLock()
	defer db.mu.RUnlock()

	out := []User{}
	for _, u := range db.Users {
		if u.DeletedAt != nil {
			out = append(out, copyUser(u))
		}
	}
	return out
}

// ListAllUsers は削除済みを含む全行を返します（いわゆる Unscoped）。
func (db *DB) ListAllUsers() []User {
	db.mu.RLock()
	defer db.mu.RUnlock()

	out := make([]User, 0, len(db.Users))
	for _, u := range db.Users {
		out = append(out, copyUser(u))
	}
	return out
}

// DeleteUser はユーザーを論理削除（DeletedAt に現在時刻をセット）します。
// 紐づく記事も同じ時刻で論理削除します（論理削除では ON DELETE CASCADE が効かないため手動）。
func (db *DB) DeleteUser(id int) error {
	db.mu.Lock()
	defer db.mu.Unlock()

	idx := -1
	for i, u := range db.Users {
		if u.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrUserNotFound
	}
	if db.Users[idx].DeletedAt != nil {
		return ErrUserDeleted
	}

	now := db.now()
	db.Users[idx].DeletedAt = &now
	db.activeUserCount-- // ← これも忘れてはいけない

	// 【要件2】記事も論理削除する。ただし posts テーブルの全行（過去の墓場ぶんも含む）を舐める。
	for i := range db.Posts {
		if db.Posts[i].UserID == id && db.Posts[i].DeletedAt == nil {
			t := now
			db.Posts[i].DeletedAt = &t
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Posts
// ---------------------------------------------------------------------------

// CreatePost は現役ユーザーの記事を作成します。
func (db *DB) CreatePost(userID int, title string) (Post, error) {
	db.mu.Lock()
	defer db.mu.Unlock()

	if !db.activeUserExists(userID) { // ← 外部キーだけでは退会者を弾けない
		return Post{}, ErrUserNotFound
	}
	p := Post{ID: db.nextPostID, UserID: userID, Title: title}
	db.nextPostID++
	db.Posts = append(db.Posts, p)
	return p, nil
}

// GetAllActivePosts はトップページ用に、表示してよい記事の一覧を返します。
//
// 【要件2】退会時に記事も DeletedAt を入れているが、それだけに頼ると
// 「退会処理の途中で落ちた」「誰かが手で users だけ UPDATE した」「記事の削除を戻した」
// といった時に退会者の記事が表に出る。そのため SQL でいう
//
//	SELECT p.* FROM posts p
//	JOIN users u ON u.id = p.user_id
//	WHERE p.deleted_at IS NULL AND u.deleted_at IS NULL
//
// と同じく、両方のテーブルの DeletedAt を毎回確認する。
func (db *DB) GetAllActivePosts() []Post {
	db.mu.RLock()
	defer db.mu.RUnlock()

	active := db.activeUserIDs()
	out := []Post{}
	for _, p := range db.Posts {
		if p.DeletedAt == nil && active[p.UserID] {
			out = append(out, copyPost(p))
		}
	}
	return out
}

// ListPostsByUser は指定ユーザーの公開中の記事一覧を返します。
func (db *DB) ListPostsByUser(userID int) []Post {
	db.mu.RLock()
	defer db.mu.RUnlock()

	if !db.activeUserExists(userID) { // 投稿者が退会済みなら何も見せない
		return []Post{}
	}
	out := []Post{}
	for _, p := range db.Posts {
		if p.UserID == userID && p.DeletedAt == nil {
			out = append(out, copyPost(p))
		}
	}
	return out
}

// ListDeletedPosts は削除済み記事の一覧を返します。
func (db *DB) ListDeletedPosts() []Post {
	db.mu.RLock()
	defer db.mu.RUnlock()

	out := []Post{}
	for _, p := range db.Posts {
		if p.DeletedAt != nil {
			out = append(out, copyPost(p))
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func (db *DB) activeUserExists(id int) bool {
	for _, u := range db.Users {
		if u.ID == id && u.DeletedAt == nil {
			return true
		}
	}
	return false
}

func (db *DB) activeUserIDs() map[int]bool {
	m := make(map[int]bool, db.activeUserCount)
	for _, u := range db.Users {
		if u.DeletedAt == nil {
			m[u.ID] = true
		}
	}
	return m
}

// copyUser / copyPost は DeletedAt ポインタを複製し、呼び出し側からDB内部を書き換えられないようにします。
func copyUser(u User) User {
	if u.DeletedAt != nil {
		t := *u.DeletedAt
		u.DeletedAt = &t
	}
	return u
}

func copyPost(p Post) Post {
	if p.DeletedAt != nil {
		t := *p.DeletedAt
		p.DeletedAt = &t
	}
	return p
}
