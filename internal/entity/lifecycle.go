package entity

import (
	"database/sql"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/unkmonster/tmd/internal/database"
)

const entityDeleteBatchSize = 100

type entitySpec struct {
	kind                string
	ownerID             uint64
	ownerKey            string
	parentDir           string
	db                  *sqlx.DB
	created             *bool
	id                  *sql.NullInt32
	name                *string
	description         string
	locate              func() (bool, error)
	createRecord        func() error
	deleteRecord        func(int32) error
	updateNameIfCurrent func(id int, currentName, newName string) (bool, error)
	refreshFromDB       func(id int) (found bool, identityOK bool, err error)
}

func (s *entitySpec) requireInitialized() error {
	if s == nil {
		return fmt.Errorf("entity is nil or uninitialized")
	}
	return nil
}

func (s *entitySpec) requireRecorded() error {
	if err := s.requireInitialized(); err != nil {
		return err
	}
	if !*s.created {
		return fmt.Errorf("%s was not created", s.description)
	}
	return nil
}

func (s *entitySpec) refresh() error {
	if !s.id.Valid || s.id.Int32 <= 0 {
		return fmt.Errorf("%s has an invalid database id", s.description)
	}
	found, identityOK, err := s.refreshFromDB(int(s.id.Int32))
	if err != nil {
		return fmt.Errorf("refresh %s: %w", s.description, err)
	}
	if !found {
		return fmt.Errorf("%w: %s no longer exists", ErrNotFound, s.description)
	}
	if !identityOK {
		return fmt.Errorf("%w: stable identity changed for %s", ErrConcurrentUpdate, s.description)
	}
	return nil
}

func (s *entitySpec) create(name string) error {
	if s.db == nil {
		return fmt.Errorf("create %s: database is nil", s.description)
	}
	unlockEntity := lockEntityOperation(s.kind, s.ownerKey, s.parentDir)
	defer unlockEntity()
	unlockParent := lockEntityStorageParent(s.parentDir)
	defer unlockParent()

	if *s.created {
		return fmt.Errorf("%s already exists", s.description)
	}
	exists, err := s.locate()
	if err != nil {
		return fmt.Errorf("check existing %s: %w", s.description, err)
	}
	if exists {
		*s.created = true
		return fmt.Errorf("%s already exists", s.description)
	}

	path, err := entityPath(s.parentDir, name)
	if err != nil {
		return fmt.Errorf("create %s: %w", s.description, err)
	}
	change, err := ensureEntityDirectory(path)
	if err != nil {
		return err
	}

	// 无论目录是否新建都检查归属，防止不同实体因大小写或尾点归一化映射到同一目录。
	owned, ownerErr := entityDirectoryOwnedByAnother(s.db, s.parentDir, path, s.kind, s.ownerID)
	if ownerErr != nil {
		return change.rollback(fmt.Errorf("create %s: %w", s.description, ownerErr))
	}
	if owned {
		return change.rollback(fmt.Errorf("%w: create %s: directory %q already belongs to another entity", ErrPathConflict, s.description, path))
	}

	oldName := *s.name
	oldID := *s.id
	*s.name = name
	if err := s.createRecord(); err != nil {
		*s.name = oldName
		*s.id = oldID
		return change.rollback(fmt.Errorf("create %s database record: %w", s.description, err))
	}
	*s.created = true
	return nil
}

func (s *entitySpec) remove() error {
	if s.db == nil {
		return fmt.Errorf("remove %s: database is nil", s.description)
	}
	unlockEntity := lockEntityOperation(s.kind, s.ownerKey, s.parentDir)
	defer unlockEntity()
	unlockParent := lockEntityStorageParent(s.parentDir)
	defer unlockParent()

	if err := s.requireRecorded(); err != nil {
		return err
	}
	if err := s.refresh(); err != nil {
		return err
	}
	if *s.name == "" {
		if err := s.deleteRecord(s.id.Int32); err != nil {
			return fmt.Errorf("delete legacy empty-name %s database record: %w", s.description, TranslateError(err))
		}
		*s.created = false
		s.id.Valid = false
		s.id.Int32 = 0
		return nil
	}
	path, err := storedEntityPath(s.parentDir, *s.name)
	if err != nil {
		return fmt.Errorf("remove %s: %w", s.description, err)
	}
	staged, err := stageEntityDirectoryRemoval(s.db, path)
	if err != nil {
		return err
	}
	if err := s.deleteRecord(s.id.Int32); err != nil {
		return staged.rollback(s.db, fmt.Errorf("delete %s database record: %w", s.description, TranslateError(err)))
	}

	*s.created = false
	s.id.Valid = false
	s.id.Int32 = 0
	return staged.commit(s.db)
}

func (s *entitySpec) rename(name string) error {
	if s.db == nil {
		return fmt.Errorf("rename %s: database is nil", s.description)
	}
	if err := ValidateName(name); err != nil {
		return err
	}
	unlockEntity := lockEntityOperation(s.kind, s.ownerKey, s.parentDir)
	defer unlockEntity()
	unlockParent := lockEntityStorageParent(s.parentDir)
	defer unlockParent()

	if err := s.requireRecorded(); err != nil {
		return err
	}
	if err := s.refresh(); err != nil {
		return err
	}
	if *s.name == name {
		path, err := storedEntityPath(s.parentDir, *s.name)
		if err != nil {
			return err
		}
		_, err = ensureEntityDirectory(path)
		return err
	}

	oldName := *s.name
	targetPath, targetErr := entityPath(s.parentDir, name)
	if targetErr != nil {
		return fmt.Errorf("rename %s: %w", s.description, targetErr)
	}
	owned, ownerErr := entityDirectoryOwnedByAnother(s.db, s.parentDir, targetPath, s.kind, s.ownerID)
	if ownerErr != nil {
		return fmt.Errorf("rename %s: %w", s.description, ownerErr)
	}
	if owned {
		return fmt.Errorf("%w: rename %s: target directory %q already belongs to another entity", ErrPathConflict, s.description, targetPath)
	}

	var change directoryChange
	var err error
	if oldName == "" {
		change, err = recoverEmptyStoredEntityDirectory(targetPath)
		if err != nil {
			return fmt.Errorf("recover legacy empty-name %s directory: %w", s.description, err)
		}
	} else {
		change, err = renameEntityDirectory(s.parentDir, oldName, name)
	}
	if err != nil {
		return err
	}

	updated, err := s.updateNameIfCurrent(int(s.id.Int32), oldName, name)
	if err != nil {
		return change.rollback(fmt.Errorf("update %s database record: %w", s.description, err))
	}
	if !updated {
		found, _, refreshErr := s.refreshFromDB(int(s.id.Int32))
		if refreshErr != nil {
			return change.rollback(fmt.Errorf("verify %s after stale rename: %w", s.description, refreshErr))
		}
		if !found {
			return change.rollback(fmt.Errorf("%w: %s no longer exists", ErrNotFound, s.description))
		}
		return change.rollback(fmt.Errorf("%w: %s no longer has name %q", ErrConcurrentUpdate, s.description, oldName))
	}
	*s.name = name
	return nil
}

func (s *entitySpec) path() (string, error) {
	if *s.created {
		return storedEntityPath(s.parentDir, *s.name)
	}
	return entityPath(s.parentDir, *s.name)
}

func (s *entitySpec) entityName() (string, error) {
	if !*s.created {
		return "", fmt.Errorf("the name of %s is unset", s.description)
	}
	return *s.name, nil
}

func (s *entitySpec) entityID() (int, error) {
	if err := s.requireRecorded(); err != nil {
		return 0, err
	}
	if !s.id.Valid || s.id.Int32 <= 0 {
		return 0, fmt.Errorf("%s has an invalid database id", s.description)
	}
	return int(s.id.Int32), nil
}

// RemoveAllUserEntities 按实体生命周期批量移除指定用户的全部存储实体。
func RemoveAllUserEntities(db *sqlx.DB, userID uint64) error {
	for {
		entities, err := database.QueryUserEntities(db, "user_id = ?", []interface{}{userID}, "", entityDeleteBatchSize, 0)
		if err != nil {
			return err
		}
		if len(entities) == 0 {
			return nil
		}
		for i := range entities {
			if err := NewUserEntityFromRecord(db, &entities[i]).Remove(); err != nil {
				return err
			}
		}
	}
}

// RemoveAllListEntities 按实体生命周期批量移除指定列表的全部存储实体。
func RemoveAllListEntities(db *sqlx.DB, listID uint64) error {
	for {
		listEntities, err := database.QueryLstEntities(db, "lst_id = ?", []interface{}{listID}, "", entityDeleteBatchSize, 0)
		if err != nil {
			return err
		}
		if len(listEntities) == 0 {
			return nil
		}
		for i := range listEntities {
			if err := NewListEntityFromRecord(db, &listEntities[i]).Remove(); err != nil {
				return err
			}
		}
	}
}
