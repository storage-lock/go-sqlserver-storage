# Changelog

## v0.1.4
_发布日期：2027-01-01_

- build: 依赖升级到 `go-sql-based-storage` v0.1.6（Health 的 nil 接收者守卫：零值方言上调用探活不再 SIGSEGV）。
- docs: 建表语句处的历史疑问（是否与驱动名称有关）落成结论注释：`IF NOT EXISTS` 是 T-SQL 语法与驱动无关，旧版因缺 `owner_id` 列必须弃用。

## v0.1.3
_发布日期：2026-12-30_

- build: 依赖对齐到 go-storage v0.2.0 / go-storage-lock v0.3.8

## v0.0.3
_发布日期：2026-10-24_

- build: require published go-events v0.0.5

## v0.0.2
_发布日期：2026-10-12_

- build: 依赖改为已发布版本，移除本地 replace
- 更新 go-sqlserver-storage
- feat: 实现 Capabilities() 方法
- 升级go-storage-test-helper版本
- 把SqlServer主键重复的错误转换为StorageLock框架内部的Version Miss的错误
- SqlServerConnectionManager支持从sql.DB创建
- 修改为基于sql based storage实现
- 升级storage版本
- 增加github action ci
- 完善文档
- 完善API
- 增加本地测试docker脚本
- 增加examples

## v0.0.1
_发布日期：2023-08-06_

- rename func

## v0.1.2
_发布日期：2026-12-30_

### 测试

- 临时探针 zz_* 转正为正式回归测试

