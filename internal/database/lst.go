package database

import (
	"fmt"

	"github.com/jmoiron/sqlx"
)

func CreateLst(db *sqlx.DB, lst *Lst) error {
	stmt := `INSERT INTO lsts(id, name, owner_user_id) VALUES(:id, :name, :owner_user_id)`
	_, err := db.NamedExec(stmt, &lst)
	if err != nil {
		return fmt.Errorf("failed to create list %d (%s): %w", lst.Id, lst.Name, err)
	}
	return nil
}

func GetLst(db *sqlx.DB, lid uint64) (*Lst, error) {
	stmt := `SELECT * FROM lsts WHERE id = ?`
	result := &Lst{}
	err := db.Get(result, stmt, lid)
	return handleGetResultWithContext(result, err, "failed to get list %d: %w", lid)
}

func UpdateLst(db *sqlx.DB, lst *Lst) error {
	stmt := `UPDATE lsts SET name=?, owner_user_id=? WHERE id=?`
	result, err := db.Exec(stmt, lst.Name, lst.OwnerUserId, lst.Id)
	if err != nil {
		return fmt.Errorf("failed to update list %d: %w", lst.Id, err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("list %d not found, cannot update: %w", lst.Id, ErrLstNotFound)
	}
	return nil
}

func DelLst(db *sqlx.DB, lid uint64) error {
	return withTx(db, func(tx *sqlx.Tx) error {
		if _, err := tx.Exec("DELETE FROM user_links WHERE parent_lst_entity_id IN (SELECT id FROM lst_entities WHERE lst_id = ?)", lid); err != nil {
			return fmt.Errorf("failed to delete user links for list %d: %w", lid, err)
		}
		if _, err := tx.Exec("DELETE FROM lst_entities WHERE lst_id = ?", lid); err != nil {
			return fmt.Errorf("failed to delete lst entities for list %d: %w", lid, err)
		}
		if _, err := tx.Exec("DELETE FROM lsts WHERE id = ?", lid); err != nil {
			return fmt.Errorf("failed to delete list %d: %w", lid, err)
		}
		return nil
	})
}

// GetLstsByIDs 批量获取 lsts 记录，返回以列表 ID 为键的映射。
func GetLstsByIDs(db *sqlx.DB, ids []uint64) (map[uint64]*Lst, error) {
	result := make(map[uint64]*Lst, len(ids))
	if len(ids) == 0 {
		return result, nil
	}

	query, args, err := sqlx.In(`SELECT * FROM lsts WHERE id IN (?)`, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to build batch list query: %w", err)
	}
	rows, err := db.Queryx(db.Rebind(query), args...)
	if err != nil {
		return nil, fmt.Errorf("failed to batch get lists: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		record := &Lst{}
		if err := rows.StructScan(record); err != nil {
			return nil, fmt.Errorf("failed to scan list: %w", err)
		}
		result[record.Id] = record
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read lists: %w", err)
	}
	return result, nil
}
