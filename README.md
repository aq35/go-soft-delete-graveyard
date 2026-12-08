# go-soft-delete-graveyard
「とりあえず deleted_at つけとこう」が生む地獄と、「物理削除＋退会テーブル分離」の天国を比較するGo言語の実験場

## 使い方

```bash
go run .
go test ./...
```

- `soft_delete/`：すべての行に `DeletedAt *time.Time` を持たせる論理削除設計
- `hard_delete_archive/`：物理削除 ＋ 退会（履歴）テーブル分離設計
- [docs/COMPARISON.md](docs/COMPARISON.md)：3つの追加要件を入れた結果の辛口比較
