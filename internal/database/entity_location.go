package database

import (
	"fmt"

	"github.com/jmoiron/sqlx"
)

// EntityLocation 描述磁盘目录与所属实体的映射关系。
type EntityLocation struct {
	Kind      string `db:"kind"`
	OwnerID   uint64 `db:"owner_id"`
	Name      string `db:"name"`
	ParentDir string `db:"parent_dir"`
}

// ListEntityLocationsByParentDir 返回指定 parentDir 下的全部用户与列表实体位置记录。
func ListEntityLocationsByParentDir(db *sqlx.DB, parentDir string) ([]EntityLocation, error) {
	if db == nil {
		return nil, fmt.Errorf("entity database is nil")
	}
	var rows []EntityLocation
	if err := db.Select(&rows, `
		SELECT 'user' AS kind, user_id AS owner_id, name, parent_dir FROM user_entities WHERE parent_dir=?
		UNION ALL
		SELECT 'list' AS kind, lst_id AS owner_id, name, parent_dir FROM lst_entities WHERE parent_dir=?`,
		parentDir, parentDir); err != nil {
		return nil, fmt.Errorf("load sibling entity paths: %w", err)
	}
	return rows, nil
}

// ListAllEntityLocations 返回库中全部活跃实体的名称与父目录记录。
func ListAllEntityLocations(db *sqlx.DB) ([]EntityLocation, error) {
	if db == nil {
		return nil, fmt.Errorf("entity database is nil")
	}
	var rows []EntityLocation
	if err := db.Select(&rows, `
		SELECT 'user' AS kind, user_id AS owner_id, name, parent_dir FROM user_entities
		UNION ALL
		SELECT 'list' AS kind, lst_id AS owner_id, name, parent_dir FROM lst_entities`); err != nil {
		return nil, fmt.Errorf("load active entity paths before staged cleanup: %w", err)
	}
	return rows, nil
}
