package daemon

import (
	"github.com/corypolicht/asi/internal/runtime/store"
)

// Store is the minimal interface for schedule store operations used by
// the manage helpers.
type Store interface {
	// Save writes a schedule definition to the store.
	Save(dir string, def store.Definition) (string, error)
	// ListAll returns all schedule definitions from the store.
	ListAll(dir string) ([]store.Definition, error)
	// Delete removes a schedule definition by name.
	Delete(dir, name string) (bool, error)
}

// defaultStore is the real store implementation.
type defaultStore struct{}

func (defaultStore) Save(dir string, def store.Definition) (string, error) {
	return store.Save(dir, def)
}

func (defaultStore) ListAll(dir string) ([]store.Definition, error) {
	return store.ListAll(dir)
}

func (defaultStore) Delete(dir, name string) (bool, error) {
	return store.Delete(dir, name)
}

var theStore Store = defaultStore{}

// CreateSchedule adds a schedule definition to the store.
// The name is normalized before saving.
// Returns the path to the written file.
func CreateSchedule(dir string, def store.Definition) (string, error) {
	def.Name = store.NormalizeName(def.Name)
	return theStore.Save(dir, def)
}

// ListSchedules returns all schedule definitions from the store.
func ListSchedules(dir string) ([]store.Definition, error) {
	return theStore.ListAll(dir)
}

// RemoveSchedule deletes a schedule definition by name.
// The name is normalized before deletion.
// Returns true if a file was removed.
func RemoveSchedule(dir, name string) (bool, error) {
	name = store.NormalizeName(name)
	return theStore.Delete(dir, name)
}
