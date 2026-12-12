# Prometheus

服务端在 `GET /metrics` 以 Prometheus 文本格式导出每个序列的最新值，Prometheus 只需抓取一处就能得到整个机群的数据。采集端也可以在本机提供自己的样本，见采集端配置中的[本机 Prometheus 端点](/zh/reference/agent-config#metrics)。

## 抓取服务端

`/metrics` 需要 API 令牌。任何范围都可以，只读范围（`read`）就够了。在**账户 → API 令牌**中创建。用已登录的浏览器会话请求会得到 `403` `token_required`，不带凭据的请求得到 `401`。

```yaml
scrape_configs:
  - job_name: omniviewplus
    metrics_path: /metrics
    honor_timestamps: false   # 见下文「样本时间」
    scrape_interval: 60s
    authorization:
      type: Bearer
      credentials: ovp_pat_...
    static_configs:
      - targets: ["mon.example.com:4399"]
```

服务端通过 HTTPS 提供服务时加上 `scheme: https`；代理把服务端放在子路径下时，把路径前缀写进 `metrics_path`。[状态页的独立域名](/zh/guide/status-pages#custom-domains)上不提供 `/metrics`。

## 导出的内容

| 指标族 | 标签 | 值 |
|---|---|---|
| `ovp_<指标名>` | `device`、`device_id`、`label` | 每个序列的最新样本，带采集时间 |
| `ovp_device_up` | `device`、`device_id` | 设备的采集端已连接时为 `1`，否则为 `0` |
| `ovp_probe_up` | `probe`、`probe_id`、`kind`、`device`、`device_id` | 最近一次检查的结果：`1` 通过，`0` 失败 |
| `ovp_probe_latency_ms` | 同 `ovp_probe_up` | 最近一次检查的延迟（毫秒） |
| `ovp_alerts_firing` | `severity` | 正在触发的告警数，`info`、`warning`、`critical` 各一行 |

- `<指标名>` 是把指标名中字母、数字和 `_` 以外的字符都换成 `_` 的结果：`cpu.usage` 变为 `ovp_cpu_usage`，`net.rx_total` 变为 `ovp_net_rx_total`。
- `label` 是序列的标签，例如挂载点、网卡、磁盘、GPU、容器或存储池的名称，整机的值为 `""`。
- 只导出最近 24 小时内有更新的序列。离线超过这个时间的设备会从序列指标族中消失，但仍保留在 `ovp_device_up` 中。
- 只导出已启用且已有结果的探测。服务端自己执行的探测，`device` 和 `device_id` 为 `""`。
- 四个固定指标族不带时间戳。

### 类型

指标族的类型只取决于导出名：`ovp_net_rx_total` 和 `ovp_net_tx_total`（采集端启动以来的字节数，采集端重启时归零）是 `counter`，其余以 `_total` 结尾的是 `untyped`，其他都是 `gauge`。采集端发送了两个导出后同名的指标（例如 `net.rx_total` 和 `net_rx.total`）时，指标族仍是这个类型，那个异常的名字只能替换该设备自己的序列。

`promtool check metrics` 会对 `ovp_probe_latency_ms`、`ovp_smart_power_on_hours` 和 `ovp_traffic_days_left` 给出命名提示，因为它们的单位不是基本单位。保留这些名字是为了与面板和接口一致。

### 总计与分项

有些指标族把总计和分项放在一起。`ovp_net_rx_total{label=""}` 是一台设备所有网卡之和，所以 `sum(ovp_net_rx_total)` 会把每个字节算两遍。设备总量用 `ovp_net_rx_total{label=""}`，各网卡之和用 `sum(ovp_net_rx_total{label!=""})`。`ovp_net_tx_total`，以及其他 `""` 序列是总计的指标，都是同样的情况。

### 样本时间

序列样本带采集端采集它们的时间（毫秒）。Prometheus 会把早于当前头块（大约一到两小时）的样本当作越界而拒收。采集得很少的指标，例如每 6 小时一次的 `pkg.updates` 和每 30 分钟一次的 SMART 数据，就会出现空缺或缺失。设置 `honor_timestamps: false` 后，Prometheus 改用抓取时间作为每个样本的时间。代价是采集端离线后，数值会停住不变而不是消失，直到 24 小时的截止时间；可以用 `ovp_device_up` 区分这两种情况。

## 导出会暴露什么

持有任何用户的任何 API 令牌的人都能读取 `/metrics`。其中包含设备名称和 ID，探测的名称、ID 和类型，以及序列的标签值：挂载点，网卡、磁盘、GPU、容器和存储池的名称。其中没有 IP 地址、主机名（设备名称除外）、探测目标或设置、告警正文和令牌。请给 Prometheus 单独一个令牌，属于查看者、只读范围，以便单独吊销。

## 抓取的开销

每次抓取在一次数据库读取中读出每个序列的最新值：它会遍历整个序列表，服务端在内存中生成完整的响应，每个序列约 100 字节。500 台设备、每台约 1000 个序列时，每次抓取要用几十 MB。正在生成期间到达的抓取会共用这一次生成，所以几台 Prometheus 同时抓取只花一次的开销。没有缓存：不与别的抓取重叠的每次抓取都要付出全部开销，所以机群较大时，`scrape_interval` 请用 30 到 60 秒。生成超过 60 秒会被中止，这次抓取失败。

## 验证情况

导出格式由测试套件中的严格解析器检查。`promtool check metrics` 和真实 Prometheus 的抓取尚未在本版本上执行。
