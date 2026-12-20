package instanceconfig

import "github.com/Open-VCS/SourceLab/internal/listpage"

const (
	RepositoryWorkItemsPerPageKey     = "repositories.work_items_per_page"
	DefaultRepositoryWorkItemsPerPage = 20
)

func repositoryWorkItemsPerPageSetting() Setting {
	return Setting{
		Key: RepositoryWorkItemsPerPageKey, Label: "Work items per page",
		Description: "Default number of issues or pull requests on each page of a repository list. Comments, boards and the work dashboard keep their own page sizes.",
		Constraints: "1–100 items per page.",
		Default:     int64(DefaultRepositoryWorkItemsPerPage), Env: []string{"SOURCELAB_REPOSITORY_WORK_ITEMS_PER_PAGE"},
		Editable: true, Validate: integerRange(1, listpage.MaxSize),
	}
}

// RepositoryWorkItemsPerPage returns the effective setting, including environment
// overrides, for the next repository list request without requiring a restart.
func (m *Manager) RepositoryWorkItemsPerPage() int {
	if m != nil {
		value, ok := m.Value(RepositoryWorkItemsPerPageKey).(int64)
		if ok && value >= 1 && value <= listpage.MaxSize {
			return int(value)
		}
	}
	return DefaultRepositoryWorkItemsPerPage
}
