# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

离线期间按 09:30、09:00、09:15 的顺序缓存三条事件后，同步结果按 09:30、09:15、09:00 返回，最早发生的事件最后上传。请修复，使离线事件始终按原始上报时间从早到晚同步，同时保持时间戳保留和重复客户端编号幂等。

## 含 Bug 版本

- 仓库：vance1028/northglass-10
- 仓库地址：https://github.com/vance1028/northglass-10.git
- parent SHA：a7d477591f26070ff554b0303de2e5cdcc2bb807

## 复现步骤

```bash
git clone -- https://github.com/vance1028/northglass-10.git bug-repro
cd bug-repro
git checkout --detach a7d477591f26070ff554b0303de2e5cdcc2bb807
go test ./internal/service -run TestService_OfflineSyncReturnsChronologicalOrder -count=1 -v
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/service -run TestService_OfflineSyncReturnsChronologicalOrder -count=1 -v
=== RUN   TestService_OfflineSyncReturnsChronologicalOrder
    service_test.go:413: synced[0] = "late", want "early"
--- FAIL: TestService_OfflineSyncReturnsChronologicalOrder (0.00s)
FAIL
FAIL	patrolstation/internal/service	0.002s
FAIL

```

stderr：

```text
warning: internal/service/service_test.go has type 100755, expected 100644
warning: internal/service/service_test.go has type 100755, expected 100644

```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/service -run TestService_OfflineSyncReturnsChronologicalOrder -count=1 -v
=== RUN   TestService_OfflineSyncReturnsChronologicalOrder
    service_test.go:413: synced[0] = "late", want "early"
--- FAIL: TestService_OfflineSyncReturnsChronologicalOrder (0.00s)
FAIL
FAIL	patrolstation/internal/service	0.093s
FAIL

```

stderr：

```text
warning: internal/service/service_test.go has type 100755, expected 100644
warning: internal/service/service_test.go has type 100755, expected 100644

```

## 通过条件

定向测试证明离线事件按原始上报时间升序同步；internal/service、全量测试、构建和 vet 全部通过，现有时间戳保留与去重行为无回归。
