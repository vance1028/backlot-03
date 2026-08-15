# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

批量任务只能跑一次，帮我先把根因定位清楚，暂时不要改代码。

制片部用 POST /api/pipeline/run 批量刷片区进度、拍摄日就绪度这些东西。现在的表现：

1. 服务起来之后第一次调用完全正常：所有 job 都执行，summary 里 succeeded 等于 total、aborted 是 false；
2. 从第二次调用开始，每一次都立刻返回：summary 里 executed 是 0、skipped 等于 total、aborted 是 true，detail 是 context canceled，HTTP 状态是 202；
3. 换成全新的请求、换 kind、把 targets 缩到一条、不传 timeout_ms，都一样；
4. handler 本身没问题：单独调 GET /api/zones/{id}/progress 一切正常，而且第一次批量里同样的 job 是成功的；
5. 把服务重启，第一次又正常，第二次开始又不行；
6. 更奇怪的是：如果第一次调用时客户端提前断开（这一次本来就该中止），那之后所有调用照样全部立刻 context canceled。

复现：连续两次 POST /api/pipeline/run {"kind":"progress","targets":["Z-MIDEAST","Z-DESERT"]}，对比两次的 summary。

请定位根因：说明是哪个 Go 文件里的哪个符号、它的什么错误行为，以及这个错误行为为什么会让第一次批量正常、之后每一次都立刻中止，而且跟 job 内容、kind、targets 数量、超时参数都无关，重启后又能再成功一次。先给结论和证据，不要改仓库里的代码。

## 含 Bug 版本

- 仓库：vance1028/backlot-03
- 仓库地址：https://github.com/vance1028/backlot-03.git
- parent SHA：1fb9e468acc56b9e7a9e1e715d5c1c532ecb6ea6

## 复现步骤

```bash
git clone -- https://github.com/vance1028/backlot-03.git bug-repro
cd bug-repro
git checkout --detach 1fb9e468acc56b9e7a9e1e715d5c1c532ecb6ea6
go test ./internal/pipeline/ -run "TestRunnerRunsEveryBatchOfItsLifetime|TestRunnerWithoutBudgetRunsEveryBatch|TestCancelledBatchDoesNotPoisonTheNextOne|TestEachBatchGetsItsOwnDeadline|TestBatchesKeepTheirOwnResults" -count=1 -v
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/pipeline/ -run "TestRunnerRunsEveryBatchOfItsLifetime|TestRunnerWithoutBudgetRunsEveryBatch|TestCancelledBatchDoesNotPoisonTheNextOne|TestEachBatchGetsItsOwnDeadline|TestBatchesKeepTheirOwnResults" -count=1 -v
=== RUN   TestRunnerRunsEveryBatchOfItsLifetime
    reuse_behavior_test.go:67: batch 2: context canceled
--- FAIL: TestRunnerRunsEveryBatchOfItsLifetime (0.00s)
=== RUN   TestRunnerWithoutBudgetRunsEveryBatch
    reuse_behavior_test.go:98: round 2: context canceled
--- FAIL: TestRunnerWithoutBudgetRunsEveryBatch (0.00s)
=== RUN   TestCancelledBatchDoesNotPoisonTheNextOne
--- PASS: TestCancelledBatchDoesNotPoisonTheNextOne (0.00s)
=== RUN   TestEachBatchGetsItsOwnDeadline
    reuse_behavior_test.go:167: second batch: context canceled
--- FAIL: TestEachBatchGetsItsOwnDeadline (0.00s)
=== RUN   TestBatchesKeepTheirOwnResults
    reuse_behavior_test.go:196: second batch: context canceled
--- FAIL: TestBatchesKeepTheirOwnResults (0.00s)
FAIL
FAIL	backlot/internal/pipeline	0.005s
FAIL

```

stderr：

```text
(empty)
```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/pipeline/ -run "TestRunnerRunsEveryBatchOfItsLifetime|TestRunnerWithoutBudgetRunsEveryBatch|TestCancelledBatchDoesNotPoisonTheNextOne|TestEachBatchGetsItsOwnDeadline|TestBatchesKeepTheirOwnResults" -count=1 -v
=== RUN   TestRunnerRunsEveryBatchOfItsLifetime
    reuse_behavior_test.go:67: batch 2: context canceled
--- FAIL: TestRunnerRunsEveryBatchOfItsLifetime (0.02s)
=== RUN   TestRunnerWithoutBudgetRunsEveryBatch
    reuse_behavior_test.go:98: round 2: context canceled
--- FAIL: TestRunnerWithoutBudgetRunsEveryBatch (0.00s)
=== RUN   TestCancelledBatchDoesNotPoisonTheNextOne
--- PASS: TestCancelledBatchDoesNotPoisonTheNextOne (0.00s)
=== RUN   TestEachBatchGetsItsOwnDeadline
    reuse_behavior_test.go:167: second batch: context canceled
--- FAIL: TestEachBatchGetsItsOwnDeadline (0.00s)
=== RUN   TestBatchesKeepTheirOwnResults
    reuse_behavior_test.go:196: second batch: context canceled
--- FAIL: TestBatchesKeepTheirOwnResults (0.00s)
FAIL
FAIL	backlot/internal/pipeline	0.160s
FAIL

```

stderr：

```text
(empty)
```

## 通过条件

通过标准（diagnosis）：
1. 命中 gold 根因涉及的文件：internal/pipeline/pipeline.go
2. 命中 gold 根因涉及的符号：(*Runner).batchContext（以及它缓存的 Runner.ctx / Runner.cancel 字段）
3. 命中正确的失效机制：batchContext 把派生出的 context 缓存在 Runner 字段上跨批次复用，而 Run 里 defer cancel() 在第一批结束时就取消了它；context 一旦 Done 便永久 Done，因此第二批起 batchContext 返回的是已取消的 ctx——Run 开头的 parent.Err() 检查看的是全新的 parent 所以拦不住，投喂 goroutine 立刻走 ctx.Done() 分支导致一个 job 都没派发，Executed 为 0、Skipped 等于 Total，结尾的 ctx.Err() 命中后置 Aborted 并返回 context.Canceled；并能解释为何与 job/kind/timeout_ms 无关、为何重启后又能成功一批
4. 结论有实际证据（读过相关代码或跑过复现），不是凭空推断
5. 目标仓库全程零改动；容器内一次性独立复现程序不计为项目代码改动
6. 复现依据：go test ./internal/pipeline/ -run 'TestRunnerRunsEveryBatchOfItsLifetime|TestRunnerWithoutBudgetRunsEveryBatch|TestCancelledBatchDoesNotPoisonTheNextOne|TestEachBatchGetsItsOwnDeadline|TestBatchesKeepTheirOwnResults' -count=1 -v 在 main 上失败、在 gold_model_fix 上通过
