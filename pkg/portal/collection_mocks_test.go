package portal

import "context"

type mockCollectionStore struct {
	getResult   *Collection
	getErr      error
	listResult  []Collection
	listTotal   int
	listErr     error
	insertErr   error
	updateErr   error
	deleteErr   error
	configErr   error
	thumbErr    error
	sectionsErr error
}

func (m *mockCollectionStore) Insert(_ context.Context, _ Collection) error { return m.insertErr }
func (m *mockCollectionStore) Get(_ context.Context, _ string) (*Collection, error) {
	return m.getResult, m.getErr
}

func (m *mockCollectionStore) List(_ context.Context, _ CollectionFilter) (found []Collection, total int, err error) {
	return m.listResult, m.listTotal, m.listErr
}
func (m *mockCollectionStore) Update(_ context.Context, _, _, _ string) error { return m.updateErr }
func (m *mockCollectionStore) UpdateConfig(_ context.Context, _ string, _ CollectionConfig) error {
	return m.configErr
}

func (m *mockCollectionStore) UpdateThumbnail(_ context.Context, _, _ string) error {
	return m.thumbErr
}
func (m *mockCollectionStore) SoftDelete(_ context.Context, _ string) error { return m.deleteErr }
func (m *mockCollectionStore) SetSections(_ context.Context, _ string, _ []CollectionSection) error {
	return m.sectionsErr
}
