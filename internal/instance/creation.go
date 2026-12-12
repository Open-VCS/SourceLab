package instance

import (
	"context"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"gorm.io/gorm"
)

// CreationOpenToUsers is the live instance policy, not a grant of any
// destination-specific right. Embedded callers without a manager use defaults.
func CreationOpenToUsers(manager *instanceconfig.Manager, key string) bool {
	if manager == nil {
		allowed, _ := instanceconfig.DefaultValue(key).(bool)
		return allowed
	}
	allowed, _ := manager.Value(key).(bool)
	return allowed
}

// CanCreate checks the instance policy after the caller has independently
// established that the operation is otherwise authorized.
func CanCreate(ctx context.Context, orm *gorm.DB, manager *instanceconfig.Manager, key, user string) (bool, error) {
	if CreationOpenToUsers(manager, key) {
		return true, nil
	}
	var count int64
	err := orm.WithContext(ctx).Table("users").Where("id=? AND is_admin=? AND suspended=?", user, true, false).Count(&count).Error
	return count != 0 && err == nil, err
}
