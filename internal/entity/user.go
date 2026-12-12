package entity

import (
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/unkmonster/tmd/internal/database"
)

// UserEntity represents a user's database record and storage directory.
type UserEntity struct {
	record  *database.UserEntity
	db      *sqlx.DB
	created bool
}

// NewUserEntity loads the entity for uid and parentDir, or returns an unrecorded entity ready to create.
func NewUserEntity(db *sqlx.DB, uid uint64, parentDir string) (*UserEntity, error) {
	if db == nil {
		return nil, fmt.Errorf("create user entity: database is nil")
	}
	absParentDir, err := filepath.Abs(parentDir)
	if err != nil {
		return nil, fmt.Errorf("resolve user entity parent directory %q: %w", parentDir, err)
	}
	record, err := database.LocateUserEntity(db, uid, absParentDir)
	if err != nil {
		return nil, err
	}
	if record == nil {
		record = &database.UserEntity{UserId: uid, ParentDir: absParentDir}
		return &UserEntity{record: record, db: db}, nil
	}
	return &UserEntity{record: record, db: db, created: true}, nil
}

func (ue *UserEntity) spec() (*entitySpec, error) {
	if err := ue.requireRecord(); err != nil {
		return nil, err
	}
	return &entitySpec{
		kind:        "user",
		ownerID:     ue.record.UserId,
		ownerKey:    strconv.FormatUint(ue.record.UserId, 10),
		parentDir:   ue.record.ParentDir,
		db:          ue.db,
		created:     &ue.created,
		id:          &ue.record.Id,
		name:        &ue.record.Name,
		description: ue.description(),
		locate: func() (bool, error) {
			current, err := database.LocateUserEntity(ue.db, ue.record.UserId, ue.record.ParentDir)
			if err != nil || current == nil {
				return false, err
			}
			*ue.record = *current
			return true, nil
		},
		createRecord: func() error {
			return database.CreateUserEntity(ue.db, ue.record)
		},
		deleteRecord: func(id int32) error {
			return database.DelUserEntity(ue.db, uint32(id))
		},
		updateNameIfCurrent: func(id int, currentName, newName string) (bool, error) {
			return database.UpdateUserEntityNameIfCurrent(ue.db, id, currentName, newName)
		},
		refreshFromDB: func(id int) (bool, bool, error) {
			current, err := database.GetUserEntity(ue.db, id)
			if err != nil || current == nil {
				return false, false, err
			}
			if current.UserId != ue.record.UserId || operationParentDirKey(current.ParentDir) != operationParentDirKey(ue.record.ParentDir) {
				return true, false, nil
			}
			*ue.record = *current
			return true, true, nil
		},
	}, nil
}

func (ue *UserEntity) Create(name string) error {
	s, err := ue.spec()
	if err != nil {
		return err
	}
	return s.create(name)
}

func (ue *UserEntity) Remove() error {
	s, err := ue.spec()
	if err != nil {
		return err
	}
	return s.remove()
}

func (ue *UserEntity) Rename(name string) error {
	s, err := ue.spec()
	if err != nil {
		return err
	}
	return s.rename(name)
}

func (ue *UserEntity) Path() (string, error) {
	s, err := ue.spec()
	if err != nil {
		return "", err
	}
	return s.path()
}

// ParentDir returns the storage parent used when a profile path is not yet available.
func (ue *UserEntity) ParentDir() string {
	if ue == nil || ue.record == nil {
		return ""
	}
	return ue.record.ParentDir
}

func (ue *UserEntity) Name() (string, error) {
	s, err := ue.spec()
	if err != nil {
		return "", err
	}
	return s.entityName()
}

func (ue *UserEntity) Id() (int, error) {
	s, err := ue.spec()
	if err != nil {
		return 0, err
	}
	return s.entityID()
}

func (ue *UserEntity) LatestReleaseTime() (time.Time, error) {
	if err := ue.requireRecorded(); err != nil {
		return time.Time{}, err
	}
	return ue.record.LatestReleaseTime.Time, nil
}

func (ue *UserEntity) SetLatestReleaseTime(t time.Time) error {
	if err := ue.requireRecorded(); err != nil {
		return err
	}
	if ue.db == nil {
		return fmt.Errorf("set latest release time for %s: database is nil", ue.description())
	}
	// 与 DB 层一致（database.NormalizeTime）：存储与内存记录都归一为 UTC，
	// 避免文本序与时刻序分叉。归一化幂等，此处对内存记录再归一一次以保持内存值 == 存储值。
	t = database.NormalizeTime(t)
	err := database.SetUserEntityLatestReleaseTime(ue.db, int(ue.record.Id.Int32), t)
	if err == nil {
		ue.record.LatestReleaseTime.Time = t
		ue.record.LatestReleaseTime.Valid = true
	}
	return err
}

func (ue *UserEntity) ClearLatestReleaseTime() error {
	if err := ue.requireRecorded(); err != nil {
		return err
	}
	if ue.db == nil {
		return fmt.Errorf("clear latest release time for %s: database is nil", ue.description())
	}
	err := database.ClearUserEntityLatestReleaseTime(ue.db, int(ue.record.Id.Int32))
	if err == nil {
		ue.record.LatestReleaseTime.Valid = false
		ue.record.LatestReleaseTime.Time = time.Time{}
	}
	return err
}

func (ue *UserEntity) UserId() uint64 {
	if ue == nil || ue.record == nil {
		return 0
	}
	return ue.record.UserId
}

func (ue *UserEntity) Recorded() bool {
	return ue != nil && ue.record != nil && ue.created
}

func (ue *UserEntity) MediaCount() int32 {
	if ue == nil || ue.record == nil || !ue.record.MediaCount.Valid {
		return 0
	}
	return ue.record.MediaCount.Int32
}

// MediaCountValid reports whether media_count is present in the database record.
func (ue *UserEntity) MediaCountValid() bool {
	return ue != nil && ue.record != nil && ue.record.MediaCount.Valid
}

// NewUserEntityFromRecord restores a user entity from an existing database record.
func NewUserEntityFromRecord(db *sqlx.DB, record *database.UserEntity) *UserEntity {
	if record == nil {
		return nil
	}
	return &UserEntity{
		record:  record,
		db:      db,
		created: record.Id.Valid && record.Id.Int32 > 0,
	}
}

func (ue *UserEntity) requireRecord() error {
	if ue == nil || ue.record == nil {
		return fmt.Errorf("user entity is nil or uninitialized")
	}
	return nil
}

func (ue *UserEntity) requireRecorded() error {
	if err := ue.requireRecord(); err != nil {
		return err
	}
	if !ue.created {
		return fmt.Errorf("%s was not created", ue.description())
	}
	return nil
}

func (ue *UserEntity) description() string {
	if ue == nil || ue.record == nil {
		return "user entity <nil>"
	}
	return fmt.Sprintf("user entity [%s:%d]", ue.record.ParentDir, ue.record.UserId)
}
