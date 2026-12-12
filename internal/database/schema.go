package database

import (
	"fmt"

	"github.com/jmoiron/sqlx"
)

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER NOT NULL, 
	screen_name VARCHAR NOT NULL, 
	name VARCHAR NOT NULL, 
	protected BOOLEAN NOT NULL, 
	friends_count INTEGER NOT NULL, 
	is_accessible BOOLEAN NOT NULL DEFAULT 1,
	PRIMARY KEY (id), 
	UNIQUE (screen_name)
);

CREATE TABLE IF NOT EXISTS user_previous_names (
	id INTEGER NOT NULL, 
	user_id INTEGER NOT NULL, 
	screen_name VARCHAR NOT NULL, 
	name VARCHAR NOT NULL, 
	record_date DATE NOT NULL, 
	PRIMARY KEY (id), 
	FOREIGN KEY(user_id) REFERENCES users (id)
);

CREATE TABLE IF NOT EXISTS lsts (
	id INTEGER NOT NULL, 
	name VARCHAR NOT NULL, 
	owner_user_id INTEGER NOT NULL, 
	PRIMARY KEY (id)
);

CREATE TABLE IF NOT EXISTS lst_entities (
	id INTEGER NOT NULL, 
	lst_id INTEGER NOT NULL, 
	name VARCHAR NOT NULL, 
	parent_dir VARCHAR NOT NULL COLLATE NOCASE, 
	PRIMARY KEY (id), 
	UNIQUE (lst_id, parent_dir)
);

CREATE TABLE IF NOT EXISTS user_entities (
	id INTEGER NOT NULL, 
	user_id INTEGER NOT NULL, 
	name VARCHAR NOT NULL, 
	latest_release_time DATETIME, 
	parent_dir VARCHAR COLLATE NOCASE NOT NULL, 
	media_count INTEGER,
	PRIMARY KEY (id), 
	UNIQUE (user_id, parent_dir), 
	FOREIGN KEY(user_id) REFERENCES users (id)
);

CREATE TABLE IF NOT EXISTS user_links (
	id INTEGER NOT NULL,
	user_id INTEGER NOT NULL, 
	name VARCHAR NOT NULL, 
	parent_lst_entity_id INTEGER NOT NULL,
	PRIMARY KEY (id),
	UNIQUE (user_id, parent_lst_entity_id),
	FOREIGN KEY(user_id) REFERENCES users (id), 
	FOREIGN KEY(parent_lst_entity_id) REFERENCES lst_entities (id)
);

CREATE TABLE IF NOT EXISTS entity_removal_journal (
	staged_path VARCHAR NOT NULL,
	original_path VARCHAR NOT NULL,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (staged_path)
);
`

const indexes = `
CREATE INDEX IF NOT EXISTS idx_users_screen_name ON users(screen_name);
CREATE INDEX IF NOT EXISTS idx_users_name ON users(name);
CREATE INDEX IF NOT EXISTS idx_users_accessible ON users(is_accessible);
CREATE INDEX IF NOT EXISTS idx_users_protected ON users(protected);
CREATE INDEX IF NOT EXISTS idx_lsts_name ON lsts(name);
CREATE INDEX IF NOT EXISTS idx_lsts_owner ON lsts(owner_user_id);
CREATE INDEX IF NOT EXISTS idx_user_entities_user_id ON user_entities(user_id);
CREATE INDEX IF NOT EXISTS idx_user_entities_name ON user_entities(name);
CREATE INDEX IF NOT EXISTS idx_lst_entities_lst_id ON lst_entities(lst_id);
CREATE INDEX IF NOT EXISTS idx_user_links_user_id ON user_links(user_id);
CREATE INDEX IF NOT EXISTS idx_user_links_lst_entity ON user_links(parent_lst_entity_id);
CREATE INDEX IF NOT EXISTS idx_user_previous_names_user_id ON user_previous_names(user_id);
`

// CreateTables 创建全部表与索引。返回 error 而非 panic（只读数据库、
// 磁盘空间耗尽、索引冲突等建表错误必须是可控启动错误，由 Connect 关闭
// 连接并补充路径上下文后上抛）。
func CreateTables(db *sqlx.DB) error {
	if db == nil {
		return fmt.Errorf("create tables: database is nil")
	}
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("create tables: %w", err)
	}
	if _, err := db.Exec(indexes); err != nil {
		return fmt.Errorf("create indexes: %w", err)
	}
	return nil
}

// MigrateDatabase 对已有可读 SQLite 文件执行幂等的原地结构升级（补充 users.is_accessible
// 列以及 user_previous_names / lsts 旧列名重命名）。
func MigrateDatabase(db *sqlx.DB) error {
	type migrationStep struct {
		table     string
		sql       string
		oldColumn string // 非空表示 RENAME COLUMN，空串表示 ADD COLUMN
		newColumn string
	}
	migrations := []migrationStep{
		{
			table:     "users",
			sql:       `ALTER TABLE users ADD COLUMN is_accessible BOOLEAN NOT NULL DEFAULT 1`,
			newColumn: "is_accessible",
		},
		{
			table:     "user_previous_names",
			sql:       `ALTER TABLE user_previous_names RENAME COLUMN uid TO user_id`,
			oldColumn: "uid",
			newColumn: "user_id",
		},
		{
			table:     "lsts",
			sql:       `ALTER TABLE lsts RENAME COLUMN owner_uid TO owner_user_id`,
			oldColumn: "owner_uid",
			newColumn: "owner_user_id",
		},
	}

	for i, m := range migrations {
		exists, err := tableExists(db, m.table)
		if err != nil {
			return fmt.Errorf("migration %d failed: %w", i+1, err)
		}
		if !exists {
			continue
		}
		cols, err := getTableColumns(db, m.table)
		if err != nil {
			return fmt.Errorf("migration %d failed: %w", i+1, err)
		}
		if cols[m.newColumn] {
			continue
		}
		if m.oldColumn != "" && !cols[m.oldColumn] {
			return fmt.Errorf("migration %d failed: table %q missing expected source column %q", i+1, m.table, m.oldColumn)
		}
		if _, err := db.Exec(m.sql); err != nil {
			return fmt.Errorf("migration %d failed: %w", i+1, err)
		}
	}
	return nil
}
