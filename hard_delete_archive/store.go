// Package hard_delete_archive は「物理削除 ＋ 退会（履歴）テーブル分離」設計のインメモリDBです。
//
//   - ActiveUsers / ActivePosts : 現役データだけが入るテーブル
//   - DeletedUsers / DeletedPosts : 削除時に移動（アーカイブ）される履歴テーブル
//
// 現役テーブルには削除済みデータが一切存在しないため、読み取り系のメソッドに
// 「削除済みを除外する条件」は不要です。
//
// 追加要件への対応状況:
//
//  1. 出戻り再登録: ActiveUsers に素の UNIQUE(email) を張るだけ。最初から満たしている。
//  2. 退会ユーザーの投稿非表示: 退会時に記事を ActivePosts から移しているので、
//     ActivePosts をそのまま返せばよい。最初から満たしている。
//  3. 現役ユーザー数 / 退会一覧: len(ActiveUsers) と DeletedUsers をそのまま返す。
//
// 代わりに、退会処理（DeleteUser）は「4テーブルにまたがる移動」になり、
// 1つのトランザクションで行わないと現役にも履歴にもいない（または両方にいる）データが生まれる。
package hard_delete_archive

import (
	"errors"
	"slices"
	"sync"
	"time"
)

var (
	ErrEmailTaken   = errors.New("hard_delete_archive: email already exists")
	ErrUserNotFound = errors.New("hard_delete_archive: user not found")
)

// User は現役ユーザーです（削除フラグは持たない）。
type User struct {
	ID    int
	Email string
	Name  string
}

// Post は公開中の記事です（削除フラグは持たない）。
type Post struct {
	ID     int
	UserID int
	Title  string
}

// DeletedUser は退会済みユーザーの履歴です。DeletedAt は必ず値を持つ（nil にならない）。
type DeletedUser struct {
	ID        int
	Email     string
	Name      string
	DeletedAt time.Time
}

// DeletedPost は削除済み記事の履歴です。
type DeletedPost struct {
	ID        int
	UserID    int
	Title     string
	DeletedAt time.Time
}

// DB は現役テーブルと履歴テーブルを分けて持つインメモリDBです。
type DB struct {
	mu           sync.RWMutex
	ActiveUsers  []User
	DeletedUsers []DeletedUser
	ActivePosts  []Post
	DeletedPosts []DeletedPost
	nextUserID   int
	nextPostID   int
	now          func() time.Time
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

// CreateUser はユーザーを登録します。Email の重複は ActiveUsers の中だけで判定します。
func (db *DB) CreateUser(email, name string) (User, error) {
	db.mu.Lock()
	defer db.mu.Unlock()

	if db.indexOfUserByEmail(email) >= 0 {
		return User{}, ErrEmailTaken
	}
	u := User{ID: db.nextUserID, Email: email, Name: name}
	db.nextUserID++ // ID は再利用しない（履歴テーブルの ID と衝突させない）
	db.ActiveUsers = append(db.ActiveUsers, u)
	return u, nil
}

// GetUser は現役ユーザーをIDで取得します。
func (db *DB) GetUser(id int) (User, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()

	if i := db.indexOfUser(id); i >= 0 {
		return db.ActiveUsers[i], nil
	}
	return User{}, ErrUserNotFound
}

// FindUserByEmail は現役ユーザーを Email で検索します。
func (db *DB) FindUserByEmail(email string) (User, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()

	if i := db.indexOfUserByEmail(email); i >= 0 {
		return db.ActiveUsers[i], nil
	}
	return User{}, ErrUserNotFound
}

// ListUsers は現役ユーザーの一覧を返します。
func (db *DB) ListUsers() []User {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return append([]User{}, db.ActiveUsers...)
}

// CountActiveUsers は現役ユーザー数を返します。
// 【要件3】現役テーブルの件数がそのまま答え。カウンタを別に持つ必要はない。
func (db *DB) CountActiveUsers() int {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return len(db.ActiveUsers)
}

// GetWithdrawnUsers は監査用に、退会済みユーザーの一覧と退会日時を返します。
// 【要件3】履歴テーブルをそのまま返す。DeletedAt は time.Time なので nil の心配も無い。
// 同じ Email が複数回出てくることがある（退会 → 出戻り → 再退会）。
func (db *DB) GetWithdrawnUsers() []DeletedUser {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return append([]DeletedUser{}, db.DeletedUsers...)
}

// DeleteUser はユーザーを ActiveUsers から物理削除し、DeletedUsers へ移動します。
// 紐づく記事も同様に ActivePosts から DeletedPosts へ移動します。
// ロック内でまとめて行うため、1トランザクションとして扱われます。
func (db *DB) DeleteUser(id int) error {
	db.mu.Lock()
	defer db.mu.Unlock()

	i := db.indexOfUser(id)
	if i < 0 {
		return ErrUserNotFound
	}
	now := db.now()

	// 1. 記事をアーカイブ → ActivePosts から物理削除
	db.ActivePosts = slices.DeleteFunc(db.ActivePosts, func(p Post) bool {
		if p.UserID != id {
			return false
		}
		db.DeletedPosts = append(db.DeletedPosts, DeletedPost{
			ID: p.ID, UserID: p.UserID, Title: p.Title, DeletedAt: now,
		})
		return true
	})

	// 2. ユーザーをアーカイブ → ActiveUsers から物理削除
	u := db.ActiveUsers[i]
	db.DeletedUsers = append(db.DeletedUsers, DeletedUser{
		ID: u.ID, Email: u.Email, Name: u.Name, DeletedAt: now,
	})
	db.ActiveUsers = slices.Delete(db.ActiveUsers, i, i+1)
	return nil
}

// ---------------------------------------------------------------------------
// Posts
// ---------------------------------------------------------------------------

// CreatePost は現役ユーザーの記事を作成します。
func (db *DB) CreatePost(userID int, title string) (Post, error) {
	db.mu.Lock()
	defer db.mu.Unlock()

	if db.indexOfUser(userID) < 0 {
		return Post{}, ErrUserNotFound
	}
	p := Post{ID: db.nextPostID, UserID: userID, Title: title}
	db.nextPostID++
	db.ActivePosts = append(db.ActivePosts, p)
	return p, nil
}

// GetAllActivePosts はトップページ用に、表示してよい記事の一覧を返します。
// 【要件2】退会者の記事は退会時に DeletedPosts へ移っているので、条件は何も要らない。
func (db *DB) GetAllActivePosts() []Post {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return append([]Post{}, db.ActivePosts...)
}

// ListPostsByUser は指定ユーザーの公開中の記事一覧を返します。
func (db *DB) ListPostsByUser(userID int) []Post {
	db.mu.RLock()
	defer db.mu.RUnlock()

	out := []Post{}
	for _, p := range db.ActivePosts {
		if p.UserID == userID {
			out = append(out, p)
		}
	}
	return out
}

// ListDeletedPosts は削除済み記事履歴の一覧を返します。
func (db *DB) ListDeletedPosts() []DeletedPost {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return append([]DeletedPost{}, db.DeletedPosts...)
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func (db *DB) indexOfUser(id int) int {
	for i, u := range db.ActiveUsers {
		if u.ID == id {
			return i
		}
	}
	return -1
}

func (db *DB) indexOfUserByEmail(email string) int {
	for i, u := range db.ActiveUsers {
		if u.Email == email {
			return i
		}
	}
	return -1
}
