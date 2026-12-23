# 0005 SQLite 存储与配置加载

## 决定

### SQLite 存储

- 驱动选 modernc.org/sqlite（纯 Go 实现），二进制免 CGO，容器可用普通 alpine。
- 打开数据库启用 WAL 与 busy_timeout；连接池限制为单连接（SQLite 单写者，代理只在管理操作
  与后台用量 writer 写入；WAL + busy timeout 吸收偶发重叠）。
- 新库由 CREATE TABLE 建全量 schema；旧库启动时按 ensureUsageColumn 模式逐列检查补齐，
  不清空既有记账数据。旧版本写入的空 JSON 列按空值容错。
- 动态数据均存 SQLite：providers、api_keys、aliases、model_prices、settings、usage_events；
  providers 首次启动由配置文件种子导入；settings 保存 UI 覆盖值（如 retention）。
- provider 记录字段为 snake_case JSON，与 TOML 一致；enabled 省略视为开启；
  ToConfig/FromConfig 做存储记录与运行时配置互转；零时长序列化为空串以匹配 UI；
  update 时 created_at 由数据库保留而非写回；供应商改名迁移其价格行，删除供应商
  级联删除其价格行。
- 别名、API Key 的唯一性依赖表 UNIQUE 约束；API Key secret 不可改，名称/启用/白名单可改；
  别名删除/修改按 id；列表 oldest first。
- 用量写入批量事务（usageFlushBatch），后台 writer 在关闭时先排空再退出。

### 配置加载

- 配置为 TOML；字符串支持 ${ENV_VAR} 展开。引用未设置变量是加载错误（防止忘配密钥变成空凭证）。
- 展开是注释感知的：TOML 注释（行内 # 之后）里的 ${VAR} 原样保留不校验，使注释掉的示例
  供应商不要求运维导出对应 env；引号字符串中的 # 仍是字面量；字符串内 ${VAR} 才展开。
  基本字符串支持转义，字面量字符串不支持。
- 配置路径默认 config.toml，环境变量 CONFIG_PATH 覆盖 -config 标志。
- 默认值：上游非流式超时 5 分钟（流式由下游连接与客户端断连约束，不设总超时）；
  上游重试次数默认 1（指针字段：省略用默认，显式 0 表示禁用重试）；重试退避 500ms 起
  每次翻倍；shutdown_timeout 必须短于编排器 kill 宽限期；日志 50MB / 7 天；
  用量保留 90 天；限流 window 默认 60s 且 requests 省略即关闭限流。
- 时间字段用自定义 Duration 解码 TOML 字符串（如 90s、5m），输出 Go duration 语法。
- web_base_url 规范化为裸路径段列表：空值默认 ui，去首尾斜杠，多段路径保留；
  Load 中校验不得与 API 前缀（v1、admin）冲突、字符集安全可用于 ServeMux；仅斜杠输入会
  归一化为空并由上层处理。
- 日志级别未知值回退 info 而不阻止启动（日志配置笔误不应拖垮网关）。

## 影响

- 配置与运行态分离：配置文件只保留启动级设置与首次种子；供应商/Key/别名/价格/保留天数
  在管理台持久化到 SQLite。
