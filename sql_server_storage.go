package sqlserver_storage

import (
	"context"
	"errors"
	"fmt"
	sql_based_storage "github.com/storage-lock/go-sql-based-storage"
	"github.com/storage-lock/go-storage"
	storage_lock "github.com/storage-lock/go-storage-lock"
	"strings"
	"time"

	_ "github.com/denisenkom/go-mssqldb"
)

type SqlServerStorage struct {
	*sql_based_storage.SqlBasedStorage
	options       *SqlServerStorageOptions
	tableFullName string
}

var _ storage.Storage = &SqlServerStorage{}

// NewSqlServerStorage 创建一个基于SqlServer的Storage
func NewSqlServerStorage(ctx context.Context, options *SqlServerStorageOptions) (*SqlServerStorage, error) {

	// 参数检查
	if err := options.Check(); err != nil {
		return nil, err
	}
	if options.TableName == "" {
		options.TableName = storage.DefaultStorageTableName
	}

	// sql storage的基础Storage
	baseStorageOption := sql_based_storage.NewSqlBasedStorageOptions().
		SetConnectionManager(options.ConnectionManager).
		SetSqlProvider(sql_based_storage.NewSql92Provider()).
		SetTableFullName(options.TableName).
		SetTimeProvider(options.TimeProvider)
	// 这里的 provider、连接管理器和表名都由本构造函数补齐，NewSqlBasedStorage 的校验不会失败。
	baseStorage, _ := sql_based_storage.NewSqlBasedStorage(baseStorageOption)

	s := &SqlServerStorage{
		SqlBasedStorage: baseStorage,
		options:         options,
	}

	err := s.Init(ctx)
	if err != nil {
		return nil, err
	}

	return s, nil
}

const StorageName = "sql-server-storage"

func (x *SqlServerStorage) GetName() string {
	return StorageName
}

// Capabilities 声明 SQL Server 存储支持的能力
// SQL Server 通过主键唯一约束和 WHERE 条件更新天然支持 CAS，
// 通过 CURRENT_TIMESTAMP 提供数据库服务器时间
func (x *SqlServerStorage) Capabilities() []storage.StorageCapability {
	return []storage.StorageCapability{
		storage.CapabilityCAS,
		storage.CapabilityReliableTime,
		storage.CapabilityWatch,
	}
}

func (x *SqlServerStorage) Watch(ctx context.Context, lockId string) (<-chan *storage.LockInformation, error) {
	return storage.NewPollingLockWatcher(x, 500*time.Millisecond).Watch(ctx, lockId)
}

func (x *SqlServerStorage) Init(ctx context.Context) (returnError error) {

	db, err := x.options.ConnectionManager.Take(ctx)
	if err != nil {
		return err
	}
	defer func() {
		err := x.options.ConnectionManager.Return(ctx, db)
		if returnError == nil {
			returnError = err
		}
	}()

	// 创建存储锁信息需要的表
	tableFullName := x.options.TableName
	// 建表语法说明（原注释里的疑问已定论）：IF NOT EXISTS (...) 是 SQL Server 的 T-SQL 语法，
	// 与驱动名称无关，换 T-SQL 方言的驱动都成立；真正约束是它只认 sys.tables/sys.schemas
	// 这类系统视图，PG/MySQL 的写法在这里执行不过去。下面两段被注释掉的旧写法只是历史存档：
	// 上面那版用 SYSOBJECTS + XTYPE='U' 判断表是否存在（自 SQL Server 2005 起被 sys.tables 取代，
	// 兼容视图仍在但不推荐），更要命的是它的 CREATE 列清单里缺 owner_id 列——建出来的表结构与
	// 下面实际使用的 INSERT（带 owner_id）不一致，插入会直接失败，所以必须用下面这版。
	//createTableSql := `IF NOT EXISTS (SELECT * FROM SYSOBJECTS WHERE NAME='%s' AND XTYPE='U')
	//   CREATE TABLE %s (
	//       lock_id VARCHAR(255) NOT NULL PRIMARY KEY,
	//  version BIGINT NOT NULL,
	//  lock_information_json_string VARCHAR(255) NOT NULL
	//   )
	//GO`
	// 这个语法是可以的
	// 列类型修正：lock_information_json_string 原为 VARCHAR(255)，存不下带 Waiter 队列 /
	// 共享读锁 ReadOwners 集合的锁信息（序列化后轻易超过 255 字符），INSERT 会直接报
	// "String or binary data would be truncated"，在 sqlserver 上表现为持锁失败。
	// 改用 VARCHAR(MAX)（SQL Server 存大文本的事实标准，上限 2GB）。
	createTableSql := `IF NOT EXISTS (
	SELECT * FROM sys.tables t
	JOIN sys.schemas s ON (t.schema_id = s.schema_id)
	WHERE s.name = 'dbo' AND t.name = '%s')
CREATE TABLE %s (
    lock_id VARCHAR(255) NOT NULL PRIMARY KEY,
    owner_id VARCHAR(255) NOT NULL,
    version BIGINT NOT NULL,
    lock_information_json_string VARCHAR(MAX) NOT NULL
	   );`

	_, err = db.ExecContext(ctx, fmt.Sprintf(createTableSql, tableFullName, tableFullName))
	if err != nil {
		return err
	}

	x.tableFullName = tableFullName

	return nil
}

//
//func (x *SqlServerStorage) UpdateWithVersion(ctx context.Context, lockId string, exceptedVersion, newVersion storage.Version, lockInformation *storage.LockInformation) (returnError error) {
//
//	db, err := x.options.ConnectionManager.Take(ctx)
//	if err != nil {
//		return err
//	}
//	defer func() {
//		err := x.options.ConnectionManager.Return(ctx, db)
//		if returnError == nil {
//			returnError = err
//		}
//	}()
//
//	insertSql := fmt.Sprintf(`UPDATE %s SET version = ?, lock_information_json_string = ? WHERE lock_id = ? AND owner_id = ? AND version = ?`, x.tableFullName)
//	execContext, err := db.ExecContext(ctx, insertSql, newVersion, lockInformation.ToJsonString(), lockId, lockInformation.OwnerId, exceptedVersion)
//	if err != nil {
//		return err
//	}
//	affected, err := execContext.RowsAffected()
//	if err != nil {
//		return err
//	}
//	if affected == 0 {
//		return storage_lock.ErrVersionMiss
//	}
//	return nil
//}

func (x *SqlServerStorage) CreateWithVersion(ctx context.Context, lockId string, version storage.Version, lockInformation *storage.LockInformation) (returnError error) {
	returnError = x.SqlBasedStorage.CreateWithVersion(ctx, lockId, version, lockInformation)
	if returnError != nil {
		errorMsg := returnError.Error()
		// 主键重复 = 锁记录已存在，按 Storage 契约返回 ErrLockAlreadyExists。
		// 曾误映射为 ErrVersionMiss：二者在 Lock/TryLock 的抢占重试里等价，但到了
		// lockNotExists（竞态下另一竞争者先插入）只有 ErrVersionMiss 被视为可重试，
		// 改为 AlreadyExists 后与 mysql/oracle/db2 等其它方言口径一致。
		// panic: mssql: Violation of PRIMARY KEY constraint 'PK__storage___AE35FA63FDC73D2D'. Cannot insert duplicate key in object 'dbo.storage_lock'. The duplicate key value is (35dc907fdbef4eb6b61718c6d083492d).
		if strings.Contains(errorMsg, "Violation of PRIMARY KEY constraint") {
			return storage_lock.ErrLockAlreadyExists
		}
	}
	return returnError
}

//func (x *SqlServerStorage) DeleteWithVersion(ctx context.Context, lockId string, exceptedVersion storage.Version, lockInformation *storage.LockInformation) (returnError error) {
//
//	db, err := x.options.ConnectionManager.Take(ctx)
//	if err != nil {
//		return err
//	}
//	defer func() {
//		err := x.options.ConnectionManager.Return(ctx, db)
//		if returnError == nil {
//			returnError = err
//		}
//	}()
//
//	deleteSql := fmt.Sprintf(`DELETE FROM %s WHERE lock_id = ? AND owner_id = ? AND version = ?`, x.tableFullName)
//	execContext, err := db.ExecContext(ctx, deleteSql, lockId, lockInformation.OwnerId, exceptedVersion)
//	if err != nil {
//		return err
//	}
//	affected, err := execContext.RowsAffected()
//	if err != nil {
//		return err
//	}
//	if affected == 0 {
//		return storage_lock.ErrVersionMiss
//	}
//	return nil
//}
//
//func (x *SqlServerStorage) Get(ctx context.Context, lockId string) (lockInformationJsonString string, returnError error) {
//
//	db, err := x.options.ConnectionManager.Take(ctx)
//	if err != nil {
//		return "", err
//	}
//	defer func() {
//		err := x.options.ConnectionManager.Return(ctx, db)
//		if returnError == nil {
//			returnError = err
//		}
//	}()
//
//	getLockSql := fmt.Sprintf("SELECT lock_information_json_string FROM %s WHERE lock_id = ?", x.tableFullName)
//	rs, err := db.Query(getLockSql, lockId)
//	if err != nil {
//		return "", err
//	}
//	defer func() {
//		_ = rs.Close()
//	}()
//	if !rs.Next() {
//		return "", storage_lock.ErrLockNotFound
//	}
//	err = rs.Scan(&lockInformationJsonString)
//	if err != nil {
//		return "", err
//	}
//	return lockInformationJsonString, nil
//}

func (x *SqlServerStorage) GetTime(ctx context.Context) (now time.Time, returnError error) {

	// 与 SQL 基类一致：注入了外部时间源就走注入的，不再查库。
	if x.options != nil && x.options.TimeProvider != nil {
		return x.options.TimeProvider.GetTime(ctx)
	}

	db, err := x.options.ConnectionManager.Take(ctx)
	if err != nil {
		return time.Time{}, err
	}
	defer func() {
		err := x.options.ConnectionManager.Return(ctx, db)
		if returnError == nil {
			returnError = err
		}
	}()

	var zero time.Time
	// 用 QueryContext 而非 Query：ctx 取消/超时需要能中断查询，与
	// go-sql-based-storage.GetTime 的修复保持一致，否则看门狗续租路径可能卡在这里。
	rs, err := db.QueryContext(ctx, "SELECT CURRENT_TIMESTAMP")
	if err != nil {
		return zero, err
	}
	defer func() {
		_ = rs.Close()
	}()
	if !rs.Next() {
		return zero, errors.New("rs server time failed")
	}
	var databaseTime time.Time
	err = rs.Scan(&databaseTime)
	if err != nil {
		return zero, err
	}

	return databaseTime, nil
}

//func (x *SqlServerStorage) Close(ctx context.Context) error {
//	return nil
//}
//
//func (x *SqlServerStorage) List(ctx context.Context) (iterator iterator.Iterator[*storage.LockInformation], returnError error) {
//
//	db, err := x.options.ConnectionManager.Take(ctx)
//	if err != nil {
//		return nil, err
//	}
//	defer func() {
//		err := x.options.ConnectionManager.Return(ctx, db)
//		if returnError == nil {
//			returnError = err
//		}
//	}()
//
//	rows, err := db.Query(fmt.Sprintf("SELECT * FROM %s", x.tableFullName))
//	if err != nil {
//		return nil, err
//	}
//	return storage.NewSqlRowsIterator(rows), nil
//}
