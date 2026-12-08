package storage

import (
	"errors"
	"fmt"

	"github.com/autoflow/autoflow-go/internal/core"
)

// Storage error sentinels compatible with errors.Is checks across storage and server layers.
var (
	// ErrNotFound aliases core.ErrNotFound so callers can match either sentinel.
	ErrNotFound = core.ErrNotFound
	// ErrConflict indicates a state conflict (for example deleting a workflow with active executions).
	ErrConflict = errors.New("conflict")
	// ErrInvalidStoredData indicates corrupted or unparseable data read from SQLite.
	ErrInvalidStoredData = errors.New("corrupted stored data")
	// ErrDatabase indicates an underlying SQLite or driver error.
	ErrDatabase = errors.New("database error")
	// ErrMigration indicates a schema migration failure.
	ErrMigration = errors.New("database migration error")
	// ErrSerialization indicates a JSON validation or encoding error.
	ErrSerialization = errors.New("json serialization error")
)

// StorageError pairs a storage sentinel Kind with contextual details and an optional wrapped cause.
type StorageError struct {
	Kind    error
	Message string
	Err     error
}

// Error implements the error interface.
func (e *StorageError) Error() string {
	if e == nil || e.Kind == nil {
		return "storage error"
	}
	if errors.Is(e.Kind, ErrNotFound) && e.Err != nil {
		return e.Err.Error()
	}
	switch {
	case e.Message != "" && e.Err != nil:
		return fmt.Sprintf("%s: %s: %v", e.Kind.Error(), e.Message, e.Err)
	case e.Message != "":
		return fmt.Sprintf("%s: %s", e.Kind.Error(), e.Message)
	case e.Err != nil:
		return fmt.Sprintf("%s: %v", e.Kind.Error(), e.Err)
	default:
		return e.Kind.Error()
	}
}

// Unwrap exposes both the Kind sentinel and underlying Err for errors.Is and errors.As.
func (e *StorageError) Unwrap() []error {
	if e == nil {
		return nil
	}
	var errs []error
	if e.Kind != nil {
		errs = append(errs, e.Kind)
	}
	if e.Err != nil {
		errs = append(errs, e.Err)
	}
	return errs
}

func newNotFoundError(entity, id string) error {
	return &StorageError{
		Kind: ErrNotFound,
		Err:  core.NewNotFoundError(entity, id),
	}
}

func newConflictError(message string) error {
	return &StorageError{
		Kind:    ErrConflict,
		Message: message,
	}
}

func newInvalidStoredDataError(message string) error {
	return &StorageError{
		Kind:    ErrInvalidStoredData,
		Message: message,
	}
}

func wrapDBErr(message string, err error) error {
	if err == nil {
		return nil
	}
	var se *StorageError
	if errors.As(err, &se) {
		return err
	}
	return &StorageError{
		Kind:    ErrDatabase,
		Message: message,
		Err:     err,
	}
}
