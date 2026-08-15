# backlot

> 《欢迎来龙餐馆》票房突破 5 亿元。因海外战事，剧组放弃境外拍摄，改在青岛东方影都
> 搭建超过 10 万平方米的中东实景，复刻 200 多栋建筑与细节。这是我国电影工业化水平与
> 落地能力的一次集中体现。

backlot 是一座影视基地的制作管理后端，用纯 Go 编写，只依赖标准库。它管四件事：片区
里的实景建筑及其验收、摄影棚档期与候补、拍摄日通告单，以及影片的票房日报与里程碑。

所有数据都放在内存里，并预置了一份演示数据，构建完即可直接运行 HTTP 接口和命令行。

## 目录

| 包 | 职责 |
| --- | --- |
| `internal/model` | 领域类型：影片、片区、实景建筑、验收、摄影棚、档期、通告单、票房 |
| `internal/store` | 内存存储；读取返回副本，写入通过 Update 系列方法 |
| `internal/construction` | 实景建筑的搭建状态机、验收记录与片区进度 |
| `internal/schedule` | 摄影棚档期、冲突判定与候补名单 |
| `internal/boxoffice` | 票房日报的累计、日均与里程碑 |
| `internal/pipeline` | 批量任务执行，带重试与每批独立的时间预算 |
| `internal/exportx` | CSV / JSON 渲染与原子落盘 |
| `internal/report` | 基地总览、宣发看板、拍摄日就绪度与导出编排 |
| `internal/api` | HTTP 接口 |
| `cmd/backlot` | 命令行入口 |

## 构建与测试

```sh
export GOTOOLCHAIN=local
go build ./...
go vet ./...
go test ./... -count=1
```

## 命令行

```sh
go run ./cmd/backlot version
go run ./cmd/backlot overview
go run ./cmd/backlot zones
go run ./cmd/backlot structures -zone Z-MIDEAST
go run ./cmd/backlot readiness -day SD-0002
go run ./cmd/backlot stages
go run ./cmd/backlot boxoffice
go run ./cmd/backlot wall
go run ./cmd/backlot export -kind structures -target Z-MIDEAST -out out/mideast.csv
go run ./cmd/backlot export -kind callsheet -target SD-0001 -out out/SD-0001.csv
go run ./cmd/backlot serve -addr 127.0.0.1:8620
```

`serve` 默认只监听本机回环地址，并且没有任何鉴权，仅供本地使用。

## HTTP 接口

| 方法 | 路径 |
| --- | --- |
| GET | `/healthz` |
| GET | `/api/productions` `/api/zones` `/api/stages` |
| GET | `/api/zones/{id}/progress` `/api/zones/{id}/structures` `/api/zones/{id}/ready` |
| POST | `/api/zones/{id}/structures` |
| GET | `/api/structures/{id}` |
| POST | `/api/structures/{id}/advance` `/api/structures/{id}/inspect` |
| GET | `/api/stages/{id}/bookings` `/api/stages/{id}/waitlist` |
| POST | `/api/bookings` `/api/reservations` `/api/reservations/bulk` |
| DELETE | `/api/bookings/{id}` |
| GET | `/api/shootdays` `/api/shootdays/{id}` `/api/shootdays/{id}/readiness` |
| GET | `/api/boxoffice/{id}` `/api/boxoffice/{id}/wall` |
| GET | `/api/report/overview` `/api/report/stage-loads` |
| POST | `/api/exports/structures` `/api/exports/callsheet` `/api/exports/running-totals` |
| POST | `/api/pipeline/run` |

## 实景建筑的搭建与验收

```
planned ──> building ──inspect──> inspected ──> struck
                ^                     │
                └──── 返工重建 ────────┘
```

未经检验的建筑没有验收记录，因此既不算「已验收」，也不能开拍。返工回到 `building` 会
清掉旧的验收记录。

## 档期与候补

时段是半开区间 `[start_hour, end_hour)`，首尾相接不算冲突。`/api/bookings` 遇到冲突
直接回 409；`/api/reservations` 遇到冲突则把请求排进该棚该日的候补名单并回 202，其他
失败（棚不存在、超出开放时间等）原样上报。

## 票房里程碑

跟踪 1 亿、3 亿、5 亿三档。某一天的累计票房达到某一档即算当天达成，包括恰好等于该档
的情况。

## 导出的原子性

`exportx.WriteAtomic` 先把内容渲染到 `<path>.part`，只有整份渲染成功才移动到目标路径；
渲染失败时目标文件保持不动，临时文件被清理。

## 错误处理

各服务返回的错误都携带 `internal/errs` 中的 sentinel，调用方用 `errors.Is` 分类。HTTP
层据此映射状态码，命令行据此映射退出码。
