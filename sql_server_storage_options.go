package sqlserver_storage

import (
	"database/sql"

	"github.com/storage-lock/go-storage"
)

// SqlServerStorageOptions 创建基于SqlServer作为存储的Storage的选项
type SqlServerStorageOptions struct {

	// 存放锁的表的名字
	TableName string

	// 用于获取数据库连接
	ConnectionManager storage.ConnectionManager[*sql.DB]

	// TimeProvider 可选的外部时间源（NTP 等）。设置后 GetTime 不再查询数据库，
	// 直接使用注入的时间源；不设置则用服务端 CURRENT_TIMESTAMP。
	TimeProvider storage.TimeProvider
}

func NewSqlServerStorageOptions() *SqlServerStorageOptions {
	return &SqlServerStorageOptions{
		TableName: storage.DefaultStorageTableName,
	}
}

func (x *SqlServerStorageOptions) SetTableName(tableName string) *SqlServerStorageOptions {
	x.TableName = tableName
	return x
}

func (x *SqlServerStorageOptions) SetConnectionManager(connManager storage.ConnectionManager[*sql.DB]) *SqlServerStorageOptions {
	x.ConnectionManager = connManager
	return x
}

// SetTimeProvider 注入外部时间源，见字段 TimeProvider 的说明。传 nil 表示用服务端时间。
func (x *SqlServerStorageOptions) SetTimeProvider(timeProvider storage.TimeProvider) *SqlServerStorageOptions {
	x.TimeProvider = timeProvider
	return x
}

func (x *SqlServerStorageOptions) Check() error {
	if x.ConnectionManager == nil {
		return ErrSqlServerStorageOptionsConnectionManagerNil
	}
	return nil
}
