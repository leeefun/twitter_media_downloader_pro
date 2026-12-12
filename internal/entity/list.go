package entity

import (
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/jmoiron/sqlx"
	"github.com/unkmonster/tmd/internal/database"
)

// ListEntity represents a list's database record and storage directory.
type ListEntity struct {
	record  *database.LstEntity
	db      *sqlx.DB
	created bool
}

// NewListEntity loads the entity for lid and parentDir, or returns an unrecorded entity ready to create.
func NewListEntity(db *sqlx.DB, lid int64, parentDir string) (*ListEntity, error) {
	if db == nil {
		return nil, fmt.Errorf("create list entity: database is nil")
	}
	absParentDir, err := filepath.Abs(parentDir)
	if err != nil {
		return nil, fmt.Errorf("resolve list entity parent directory %q: %w", parentDir, err)
	}
	record, err := database.LocateLstEntity(db, lid, absParentDir)
	if err != nil {
		return nil, err
	}
	if record == nil {
		record = &database.LstEntity{LstId: lid, ParentDir: absParentDir}
		return &ListEntity{record: record, db: db}, nil
	}
	return &ListEntity{record: record, db: db, created: true}, nil
}

func (le *ListEntity) spec() (*entitySpec, error) {
	if err := le.requireRecord(); err != nil {
		return nil, err
	}
	return &entitySpec{
		kind:        "list",
		ownerID:     uint64(le.record.LstId),
		ownerKey:    strconv.FormatInt(le.record.LstId, 10),
		parentDir:   le.record.ParentDir,
		db:          le.db,
		created:     &le.created,
		id:          &le.record.Id,
		name:        &le.record.Name,
		description: le.description(),
		locate: func() (bool, error) {
			current, err := database.LocateLstEntity(le.db, le.record.LstId, le.record.ParentDir)
			if err != nil || current == nil {
				return false, err
			}
			*le.record = *current
			return true, nil
		},
		createRecord: func() error {
			return database.CreateLstEntity(le.db, le.record)
		},
		deleteRecord: func(id int32) error {
			return database.DelLstEntity(le.db, int(id))
		},
		updateNameIfCurrent: func(id int, currentName, newName string) (bool, error) {
			return database.UpdateLstEntityNameIfCurrent(le.db, id, currentName, newName)
		},
		refreshFromDB: func(id int) (bool, bool, error) {
			current, err := database.GetLstEntity(le.db, id)
			if err != nil || current == nil {
				return false, false, err
			}
			if current.LstId != le.record.LstId || operationParentDirKey(current.ParentDir) != operationParentDirKey(le.record.ParentDir) {
				return true, false, nil
			}
			*le.record = *current
			return true, true, nil
		},
	}, nil
}

func (le *ListEntity) Create(name string) error {
	s, err := le.spec()
	if err != nil {
		return err
	}
	return s.create(name)
}

func (le *ListEntity) Remove() error {
	s, err := le.spec()
	if err != nil {
		return err
	}
	return s.remove()
}

func (le *ListEntity) Rename(name string) error {
	s, err := le.spec()
	if err != nil {
		return err
	}
	return s.rename(name)
}

func (le *ListEntity) Path() (string, error) {
	s, err := le.spec()
	if err != nil {
		return "", err
	}
	return s.path()
}

func (le *ListEntity) Name() (string, error) {
	s, err := le.spec()
	if err != nil {
		return "", err
	}
	return s.entityName()
}

func (le *ListEntity) Id() (int, error) {
	s, err := le.spec()
	if err != nil {
		return 0, err
	}
	return s.entityID()
}

func (le *ListEntity) Recorded() bool {
	return le != nil && le.record != nil && le.created
}

// NewListEntityFromRecord restores a list entity from an existing database record.
func NewListEntityFromRecord(db *sqlx.DB, record *database.LstEntity) *ListEntity {
	if record == nil {
		return nil
	}
	return &ListEntity{
		record:  record,
		db:      db,
		created: record.Id.Valid && record.Id.Int32 > 0,
	}
}

func (le *ListEntity) requireRecord() error {
	if le == nil || le.record == nil {
		return fmt.Errorf("list entity is nil or uninitialized")
	}
	return nil
}

func (le *ListEntity) description() string {
	if le == nil || le.record == nil {
		return "list entity <nil>"
	}
	return fmt.Sprintf("list entity [%s:%d]", le.record.ParentDir, le.record.LstId)
}
