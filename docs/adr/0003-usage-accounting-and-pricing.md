# 0003 用量记账、定价与保留策略

## 决定

### 事件采集

- 用量事件由 server 层在请求完成时统一组装并写入 usage_events，适配器不直接写库；
  因此所有适配器（含未来注册的）零改动覆盖。
- 仅模型服务请求携带 provider 并入库；健康探针与管理接口不入表。
- 记账是旁路：请求路径不等待写库。RecordUsage 投入带缓冲 channel 由后台 writer 批量提交；
  channel 满时同步写入，保证不静默丢事件。写库失败只记日志并丢弃，不使网关崩溃。
- 优雅关闭时 drain 掉队列中剩余事件。价格在事务开启前查询，因为连接池只有一个连接，
  事务内查询会死锁。每条事件快照当时价格，后续改价不重写历史费用。
- 事件字段：ts（请求完成时刻，毫秒）、provider、model（请求名）、upstream_model
  （别名解析后且与请求名不同时）、stream、route（passthrough 或 translate）、status、
  latency_ms、ttfb_ms（流式为首 token）、host（上游 IP，异步 DNS 尽力解析）、
  key_id/key_name、cache_read_tokens/cache_write_tokens、各分项费用与 total_cost_nano、
  priced 标记。cache token 是 prompt_tokens 的子集。

### 定价与费用

- 价格精度为纳美元（1e-9 USD）整数：nanoPerUSD=1e9；输入 0.000002 USD/token 等于 2000，
  即 2 USD / 百万 token。管理端输入与存储均为“每 token 美元小数字符串”，解析与格式化
  全用十进制字符串移位，不经过 float64，避免浮点误差。
- 价格分四个桶：input、output、cache_read、cache_write；未填写的桶为 free（不计费），
  整行所有桶为空视为未定价（unpriced）而非免费模型。价格表保存时全部字段清空即删除该行。
- 费用计算：promptTokens 是总输入（含 cache read 与 cache write），未缓存部分按 input 单价；
  cache read/write 按各自价格；nil 桶贡献 0；total = 各分项之和。
- 价格行按 (provider, model) 键存储；供应商改名时价格随迁，删除供应商时一并删除其价格。
- 历史事件保存费用快照与 priced 标记；未定价请求计数单独进入汇总。

### 汇总与查询

- /admin/usage/summary 默认最近 7 天，支持 ?days=1|7|30 或显式 ?from=&to=（毫秒，
  半开区间 [from, to)）；显式窗口上限 usageMaxRangeDays，防止意外全表扫描；
  支持 provider/model/host 过滤。
- 返回 totals、per_provider、per_model（按 provider+model 分组，排序 total_tokens 降序）、
  per_day；单日查询可 ?bucket=hour 返回 per_hour（本地时区小时桶，仅含有数据的时段）。
  所有聚合切片必须是空数组而非 JSON null，避免前端 .map 崩溃。日/小时桶用本地时区。
- /admin/usage/events 新到旧分页，支持相同过滤；limit 上限 100。
- 保留策略默认 90 天；配置 usage.retention_days 为后备，管理台设置写 SQLite
  usage_retention_days 并优先覆盖配置。合法范围 1..3650 天（防止误清空与十年上限）；
  保存后立即按新窗口清理一次；启动时及每 24 小时自动清理；窗口每次运行重读，改设置无需重启。

## 影响

- 费用全部以美元展示；人民币需前端/业务自行换算或另行决策。
- 价格或保留策略变更不会改写历史费用，仅影响后续请求。
