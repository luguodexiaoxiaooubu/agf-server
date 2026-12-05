package main

// dbmaintain — 一次性数据库规范化工具（2026-11-04）。
//
// 用法（必须在 server/ 目录下、且 server.exe 已停止时执行）：
//   go run ./cmd/dbmaintain            # 只打印盘点，不做任何写操作
//   go run ./cmd/dbmaintain -apply     # 清无用账号 + 重写存档为规范形态
//
// 做三件事：
//   1. 删除「有账号、无角色」的账号行：accounts、account_tokens；
//   2. 删除 token_to_uid 里指向不存在角色的历史 token 行；
//   3. Load + Save 一次，把分片重写成 <uid>.db、kv_docs 重写成逐实体行。
//
// 备份在动手之前做（data/ 的 4_*.db 与 agf_save.db 已另有 work/backup_shards_20261104）。

import (
	"database/sql"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"

	_ "modernc.org/sqlite"

	"server/storage"
)

func mustOpen(path string) *sql.DB {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		log.Fatalf("open %s: %v", path, err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA busy_timeout=10000"); err != nil {
		log.Fatalf("busy_timeout: %v", err)
	}
	return db
}

func keysOf(db *sql.DB, domain string) map[string]string {
	out := map[string]string{}
	rows, err := db.Query("SELECT dkey, val FROM kv_docs WHERE domain = ?", domain)
	if err != nil {
		log.Fatalf("query %s: %v", domain, err)
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			log.Fatalf("scan %s: %v", domain, err)
		}
		out[k] = v
	}
	if err := rows.Err(); err != nil {
		log.Fatalf("rows %s: %v", domain, err)
	}
	return out
}

func main() {
	apply := flag.Bool("apply", false, "真正执行删除与重写（默认只盘点）")
	flag.Parse()

	if _, err := os.Stat("data"); err != nil {
		log.Fatalf("请在 server/ 目录下运行（找不到 data/）：%v", err)
	}
	dbPath := storage.DBPathForTest()
	fmt.Printf("全局库: %s\n", dbPath)
	db := mustOpen(dbPath)
	defer db.Close()

	accounts := keysOf(db, "accounts")
	byAcct := keysOf(db, "player_by_account")
	acctTokens := keysOf(db, "account_tokens")
	tokenToUID := keysOf(db, "token_to_uid")

	fmt.Printf("盘前: accounts=%d player_by_account=%d account_tokens=%d token_to_uid=%d\n",
		len(accounts), len(byAcct), len(acctTokens), len(tokenToUID))

	// 1) 有账号、无角色 -> 待删。
	var deadAccts []string
	for acct := range accounts {
		if _, ok := byAcct[acct]; !ok {
			deadAccts = append(deadAccts, acct)
		}
	}
	sort.Strings(deadAccts)

	// 2) token_to_uid 指向不存在的 uid -> 待删。
	liveUIDs := map[string]bool{}
	for _, uid := range byAcct {
		liveUIDs[uid] = true
	}
	var deadTokens []string
	for tok, uid := range tokenToUID {
		if !liveUIDs[uid] {
			deadTokens = append(deadTokens, tok)
		}
	}
	sort.Strings(deadTokens)

	fmt.Printf("无用账号 %d 个: %v\n", len(deadAccts), deadAccts)
	fmt.Printf("无用 token 行 %d 条（指向无角色 uid）\n", len(deadTokens))

	if !*apply {
		fmt.Println("dry-run：未改动任何数据（加 -apply 执行）")
		return
	}
	if len(deadAccts) == 0 && len(deadTokens) == 0 {
		fmt.Println("无需清理")
	}

	tx, err := db.Begin()
	if err != nil {
		log.Fatalf("begin: %v", err)
	}
	del := func(domain, dkey string) {
		if _, err := tx.Exec("DELETE FROM kv_docs WHERE domain = ? AND dkey = ?", domain, dkey); err != nil {
			_ = tx.Rollback()
			log.Fatalf("delete %s/%s: %v", domain, dkey, err)
		}
	}
	for _, acct := range deadAccts {
		del("accounts", acct)
		del("account_tokens", acct)
	}
	for _, tok := range deadTokens {
		del("token_to_uid", tok)
	}
	if err := tx.Commit(); err != nil {
		log.Fatalf("commit: %v", err)
	}
	fmt.Println("清理完成，开始 Load + Save 重写存档…")

	// 3) 重写：分片改成 <uid>.db，kv_docs 改成逐实体行（旧布局分片自动进 _legacy/）。
	s := storage.NewStore()
	if err := s.Load(); err != nil {
		log.Fatalf("store load: %v", err)
	}
	if err := s.Save(); err != nil {
		log.Fatalf("store save: %v", err)
	}
	fmt.Println("重写完成")
}
