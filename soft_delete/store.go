// Package soft_delete は「すべての行に DeletedAt *time.Time を持たせる」
// 論理削除設計のインメモリDBです。
//
// 1つのテーブル（スライス）に現役データと削除済みデータが同居するため、
// 読み取り系のメソッドはすべて「DeletedAt == nil」の条件を自分で付け忘れないように
// しなければなりません。
//
// また Email のユニーク制約は、実際のRDBで `email VARCHAR UNIQUE` を張った場合と
// 同じく「テーブル内の全行（削除済みを含む）」に対して効きます。
// そのため、退会したユーザーと同じ Email では再登録できません（論理削除の典型的な落とし穴）。
package soft_delete

import (
	"errors"
	"sync"
	"time"
)

var (
	ErrEmailTaken   = errors.New("soft_delete: email already exists (UNIQUE constraint, including soft-deleted rows)")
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
	mu         sync.RWMutex
	Users      []User
	Posts      []Post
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
// Email の重複チェックは削除済みの行も対象です（RDBの素の UNIQUE 制約と同じ挙動）。
func (db *DB) CreateUser(email, name string) (User, error) {
	db.mu.Lock()
	defer db.mu.Unlock()

	for _, u := range db.Users { // ← 削除済みも含めて全行を見る
		if u.Email == email {
			return User{}, ErrEmailTaken
		}
	}
	u := User{ID: db.nextUserID, Email: email, Name: name}
	db.nextUserID++
	db.Users = append(db.Users, u)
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
func (db *DB) FindUserByEmail(email string) (User, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()

	for _, u := range db.Users {
		if u.Email == email && u.DeletedAt == nil { // ← 忘れると退会者が返る
			return copyUser(u), nil
		}
	}
	return User{}, ErrUserNotFound
}

// ListUsers は現役ユーザーの一覧を返します。
func (db *DB) ListUsers() []User {
	db.mu.RLock()
	defer db.mu.RUnlock()

	out := make([]User, 0, len(db.Users))
	for _, u := range db.Users {
		if u.DeletedAt == nil {
			out = append(out, copyUser(u))
		}
	}
	return out
}

// ListDeletedUsers は退会済みユーザーの一覧を返します。
func (db *DB) ListDeletedUsers() []User {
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

// ListPosts は公開中（未削除）の記事一覧を返します。
func (db *DB) ListPosts() []Post {
	db.mu.RLock()
	defer db.mu.RUnlock()

	out := make([]Post, 0, len(db.Posts))
	for _, p := range db.Posts {
		if p.DeletedAt == nil {
			out = append(out, copyPost(p))
		}
	}
	return out
}

// ListPostsByUser は指定ユーザーの公開中の記事一覧を返します。
func (db *DB) ListPostsByUser(userID int) []Post {
	db.mu.RLock()
	defer db.mu.RUnlock()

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
