# 测试与验收迁移记录

本文件记录设计工单 TSI-5080 / TSI-5104 的迁移结果：`tests/acceptance/` 下旧验收项如何落成实现仓原生单测、哪些判据仍由保留的验收用例承载、哪些行为归 kosd、覆盖率口径、清理与取证。设计依据为 `tsic/kos-design@96d119fe8e44c35b79f1d4a148cb7d5ffbaf0e2a` 的 `kos-storage/`。

## 覆盖率口径

- 指标：Go 原生 `-coverprofile` 的**语句覆盖率**（语句块计数，不是逐物理行）。`make cover` 按精确比例与阈值比较，取整前判定，因此四舍五入到阈值不算通过。
- 单一测量命令（两版相同）：

  ```sh
  go test ./pkg/... ./cmd/... -count=1 -covermode=count \
    -coverpkg=./pkg/...,./cmd/... -coverprofile=coverage.out
  ```

  `-coverpkg` 列出每个生产包，因此**没有测试文件的包也被插桩**：`cmd/kos-storage-package` 在基线以 25 条零命中计入分母，不会被 `go test` 的 `[no test files]` 从 profile 漏掉。
- 防漏源：同一 target 随后用 `go list -f '{{.ImportPath}}' ./pkg/... ./cmd/...` 与 profile 比对；任一列出的包在 profile 中没有任何语句块，`make cover` 报 `production packages with no measured statements: <包>` 并失败。
- 分母：362 条生产语句（`pkg/storage` 337 + `cmd/kos-storage-package` 25），两版一致。多个测试二进制会重复写入同一语句块，`make cover` 先按块取最大命中再累计。
- 排除项（逐项）：`tests/contract/`（产物契约）与 `tests/acceptance/`（保留的验收用例）都是测试代码，不进分母；测试文件自身不计入；本仓没有生成代码。
- 两版原件（同一命令、同一 362 分母）：
  - base `4324dd5d2c7cc27877cf119e2ba0fa29e82a2122`：**82/362 = 22.65%**（`cmd` 25 条零命中；80% 门禁在基线失败，退出码非零）
  - head：**329/362 = 90.88%**（`pkg/storage` 与 `cmd` 的测试共同命中；含 `cmd` 测试经 `-coverpkg` 反哺 `pkg/storage` 的命中）
- 阈值表现：head `make cover` 通过（默认 80%，实测 90.88%，退出码 0）；`make cover COVERAGE_MIN=95` 打印 `coverage below 95%` 并以退出码非零结束。

## 命名

新增或修改的用例函数使用 `<场景>__<可观察预期结果>`，文件名与所在包按其承载的行为命名；`STORAGE-TC-*` / `STORAGE-AC-*` / `KOSD-TC-*` 只作函数上方注释与本文件迁移表的追溯，不进入函数名、目录名或文件名。新增单测使用 fake dynamic 客户端与内存替身，不启动集群、监听端口、设备或 PTY。

设计仓 `kos-storage/verification/criteria.md` 以 TC 编号作为功能点 ID。完整判定由 `make acceptance` / `make contract` 承载的入口同样按行为命名：保留验收目录是 `tests/acceptance/volume-purge/`、`application-deletion/`、`migration-succeeded/`、`migration-phase-failures/`、`migration-cleanup/`、`component-uninstall/`，文件名与函数名各说该用例判的行为，TC 编号只留在包注释里追溯。

`tests/contract/` 判的是打包产物经内核 `extension.Evaluate` 的装载、禁用、保持删除、移除与重装，属产物性质，不能用替身模拟；它留在 Go 测试入口并排除在单测覆盖率之外，由 `make contract` 单独执行。内核的有状态移除（finalizer 保持、释放、残留清单、保留语义）在 kosd `pkg/extension/deprovision_gate_test.go::TestGateReconcile__releases_a_deletion_nothing_depends_on`、`::TestGateReconcile__holds_a_deletion_for_every_dependent_edge`、`pkg/extension/removal_rules_test.go::TestWriteResiduals__writes_the_manifest_once`、`::TestApplyRetention__settles_each_declared_data_fate` 中判定，并在 kosd CI 执行；`Evaluate` 是活动请求集合的纯函数，本身不携带该状态。实际的组件删除与结果读取由 `tests/acceptance/component-uninstall/component_uninstall_test.go::TestComponentUninstall__WithdrawsThePageAndLeavesNoResidue` 在 envtest 上贯通：安装产物与第二个产品、经 API server 删除 storage 组件、再由同一 install pass 读取页面、注册与残留，由 `make acceptance` 在 CI 执行。

“迁移去向”是替代该旧验收项的包内单测（`文件::函数`）；保留项仍在 `tests/acceptance/<行为目录>`，由 `make acceptance` 在 envtest 上执行并接入 CI。

| 旧用例 | AC | 迁移去向 / 保留状态 |
|---|---|---|
| `STORAGE-TC-1` | `STORAGE-AC-1` | 已迁移：`pkg/storage/devices_test.go::TestDevicesAndPolicies__ProjectDevicesClassesAndProviders`、`pkg/storage/volumes_test.go::TestVolumes__PolicyAndSnapshotFactsAreProjected`、`::TestVolumes__SharedVolumeDowngradesSnapshotConsistency`、`::TestVolumes__SucceededAttemptIsHiddenAndTheRunningOneCarriesItsStage`、`pkg/storage/usage_readings_test.go::TestUsage__WithoutAMetricSourceStatesItIsUnmeasurable`、`pkg/storage/backups_test.go::TestBackups__PolicyCarriesItsNewestRunAndDrill`、`pkg/storage/volumes_test.go::TestDeletionTargets__FollowTheRoleAndTheVolumeOwner`、`::TestMigrationTargets__OnlyBoundVolumesBehindTheDesiredPolicy`、`pkg/storage/declaration_test.go::TestPageDeclaresSourcesAndEntries`；卸载后页面入口 `not_found` 由 `tests/acceptance/component-uninstall/` 判定 |
| `STORAGE-TC-169` | `STORAGE-AC-1` | 已迁移：只读原因（条目、卷、Provider、备份）、`pkg/storage/devices_test.go::TestProviders__OnlyTheStoredConditionsSetTheFlags`（`Verified=False` + `ConformanceFailed`）、无备份/恢复/演练/快照入口（`declaration_test.go::TestPageDeclaresSourcesAndEntries`）、`usage_readings_test.go::TestReadings__ObservedAtIsTheReadClock`（本仓写 `ObservedAt`，陈旧标记由内核页面渲染按 `KOSD-C-13` 计算） |
| `STORAGE-TC-170` | `STORAGE-AC-79` | 已迁移：`pkg/storage/volumes_test.go::TestMigrationTargets__OnlyBoundVolumesBehindTheDesiredPolicy`、`pkg/storage/declaration_test.go::TestMigrationEntryCondition`、`::TestActualPolicy__ReadsTheClaimAndItsPersistentVolume`、`::TestActualPolicy__FallsBackToTheRecordedClassWhenTheBindingIsIncomplete` |
| `STORAGE-TC-171` | `STORAGE-AC-79` | 已迁移：`pkg/storage/volumes_test.go::TestVolumes__FailedAttemptShowsItsStageReasonAndRollback`（固定六阶段顺序、失败阶段与原因、回滚结果、回滚点已清空）、`pkg/storage/declaration_test.go::TestRollbackOutcomes`、`::TestPageDeclaresSourcesAndEntries`（无回滚入口） |
| `STORAGE-TC-172` | `STORAGE-AC-80` | 已迁移：`pkg/storage/usage_readings_test.go::TestUsage__WithoutAMetricSourceStatesItIsUnmeasurable`、`pkg/storage/volumes_test.go::TestVolumes__FailedAttemptShowsItsStageReasonAndRollback`（同一卷失败前后的绑定、期望/实际策略、迁移目标与 `30m` 窗口）、`pkg/storage/declaration_test.go::TestPageDeclaresSourcesAndEntries` |
| `KOSD-TC-155` | `KOSD-AC-72` | 已迁移：`tests/contract/packagecontract_test.go::TestLifecycle__BuiltPackageInstallsWithdrawsAndReinstallsTheStoragePage`、`::TestInstall__DigestMismatchRefusesTheArtifact`；真实 API 删除后的页面 `not_found`、kind 集合/写者表不变、UID 残留判定在 `tests/acceptance/component-uninstall/` |
| `STORAGE-TC-64` | `STORAGE-AC-32` | **保留**：空/错误令牌时 PVC 保留并带释放标记的判据在 kosd 尚无单测断言，整目录继续由 `make acceptance` 执行并在 CI 跑；正确令牌与残留清单已由 kosd 单测接管 |
| `STORAGE-TC-65` | `STORAGE-AC-32` | **保留**：删除应用后 PVC 未被打上释放标记的判据在 kosd 尚无具名断言；卷保留的清单语义已由 kosd 单测接管 |
| `STORAGE-TC-66` | `STORAGE-AC-33` | **保留**：应用对象逐字段不变的判据在 kosd 尚无断言；六阶段成功、绑定切换与源 PVC 释放已由 kosd 单测接管 |
| `STORAGE-TC-67` | `STORAGE-AC-33` | **保留**：Cutover 超窗回滚与应用回到 Ready 的判据在 kosd 尚无断言（kosd 只覆盖未绑定时拒绝切换）；其余阶段失败回滚已由 kosd 单测接管 |
| `STORAGE-TC-68` | `STORAGE-AC-33` | **保留**：源 PVC 的同一 UID、释放事件指向源 PVC、以及重入 Cleanup 仍只记一个释放事件，这三项在 kosd 用例中没有等效断言；`tests/acceptance/migration-cleanup/` 继续由 `make acceptance` 在 CI 执行 |

## kosd 等效映射

保留项中已经由 kosd 单测接管的判据引用 kosd `main` 的 `8463196bc69f1ee645e952ab4d94952e974f6fa3`（`test(acceptance): migrate acceptance scripts to unit tests`），CI job `Build, vet, unit coverage and integration` 为 success：<https://github.com/tsic404/kosd/actions/runs/48442116213/job/148796242639>。

| 旧用例 | kosd 等效用例（`文件::函数`） | 实际断言 |
|---|---|---|
| `STORAGE-TC-64` | `pkg/volume/growth_test.go::TestRelease__PurgeTokenDeletesTheClaimAndClearsTheGate`、`::TestResiduals__ListsEveryReleasedClaimNoVolumeBinds`、`::TestResiduals__EmptyWhenNoClaimCarriesTheMarker` | 令牌等于卷名时删除 PVC 并清 gate；释放且无卷绑定的 PVC 进残留清单，无标记时为空 |
| `STORAGE-TC-65` | `pkg/app/uninstall_test.go::TestOrphanAbandonmentListsTheDownstreamStillInTheCluster` | 孤儿卸载清单把卷标为 `retained`、下游对象标为 abandoned，gate 释放、记录被消费 |
| `STORAGE-TC-66` | `pkg/migration/flow_test.go::TestSixPhaseFlow__ReachesSucceededWithTheSourceReleasedAndTheBindingCutOver` | 六阶段到 `Succeeded`；`boundClaim/StorageClass` 切到 `move-target/fast`；回滚点清空、健康 `Healthy`；源 PVC 带释放标记且仍存在；无残留 step Job；事件 `SourceReleased` |
| `STORAGE-TC-67` | `pkg/migration/flow_test.go::TestPreflight__ClosedWindowFailsWithoutChangingTheVolume`、`::TestPreflight__InvalidRequestFailsWithInvalidSpecAndTouchesNothing`、`::TestQuiesce__ExpiredWindowRollsBackToTheSourceBinding`、`::TestCopy__FailedJobRollsBackTheTargetAndTheBinding`、`::TestCopy__ForeignTargetClaimFailsTheAttempt`、`::TestVerify__FailedJobFailsTheAttemptInsteadOfCuttingOver`、`::TestCutover__RefusesToCutOverWithoutABoundTargetClaim` | 各注入阶段失败后绑定回到 `data/slow`、回滚点清空、目标 claim 与 Job 不残留、未切换绑定 |
| `STORAGE-TC-68` | `pkg/migration/flow_test.go::TestSixPhaseFlow__ReachesSucceededWithTheSourceReleasedAndTheBindingCutOver`、`::TestDelete__KeepsTheTargetClaimTheVolumeIsBoundTo`、`::TestCleanup__MissingSourceClaimWaitsInsteadOfCompleting` | 清理只给源 PVC 打释放标记不删除；删除迁移对象保留卷绑定的 claim；源 claim 缺失时停在 `Cleanup` 并写 `Reconciled` 条件 |

`STORAGE-TC-68` 的这三项只说明 kosd 已接管的状态机部分，不覆盖保留验收断言的差异：同一 UID 的源 PVC 未被替换、释放事件指向源 PVC、重入 Cleanup 不追加事件。因此该旧用例继续保留，不因上表而删除。

保留入口的可执行判据（`make acceptance`，目录与函数按行为命名）：

- `tests/acceptance/volume-purge/purge_token_test.go::TestPurgeToken__KeepsTheClaimUnlessTheTokenMatchesAndListsEveryReleasedClaim`（`STORAGE-TC-64`）：空令牌、错误令牌时 PVC 仍存在并带释放标记；正确令牌时 PVC 消失，残留清单只列两个已释放的 PVC。
- `tests/acceptance/application-deletion/application_deletion_test.go::TestApplicationDeletion__RemovesTheApplicationAndKeepsTheClaimUnreleased`（`STORAGE-TC-65`）：删除带卷的应用后入口与下游工作负载消失，卷与 PVC 仍在且 PVC 未带释放标记。
- `tests/acceptance/migration-succeeded/migration_succeeded_test.go::TestMigrationSucceeded__CutsOverTheBindingAndKeepsTheApplicationUnchanged`（`STORAGE-TC-66`）：成功迁移后绑定卷指向新 claim，应用对象逐字段不变，源 PVC 带释放标记且仍存在。
- `tests/acceptance/migration-phase-failures/phase_failures_test.go::TestMigrationPhaseFailures__ReturnEveryFailureToTheSourceBinding`（`STORAGE-TC-67`）：五个阶段各注入一次失败都回滚到源卷，应用回到 Ready；含 Cutover 超窗回滚。
- `tests/acceptance/migration-cleanup/migration_cleanup_test.go::TestMigrationCleanup__KeepsTheSourceClaimAndRecordsOneReleaseEvent`（`STORAGE-TC-68`）：Cleanup 后源 PVC 仍在且 UID 不变、带释放标记、只有一个指向它的释放事件；重入 Cleanup 不再发事件、不再删对象、不清释放标记。
- `tests/acceptance/component-uninstall/component_uninstall_test.go::TestComponentUninstall__WithdrawsThePageAndLeavesNoResidue`（`KOSD-AC-72`，`KOSD-TC-155` 的有状态一半）：删除 storage 组件后同一 install pass 不再报告该组件；经控制面 API 读取页面入口得到 `not_found`；第二个产品页面仍在且 Ready；Provider 注册被清空；内核 kind 集合与写者表不变；被删组件的 UID **没有残留清单对象**，解码出的**残留条目**为空（两件事分开断言）；组件对象已不存在。

上述保留项待 kosd 补齐具名单测断言后再删除；删除动作由 Lynx 按等效映射确认。本仓不永久复制 kosd 单测。

## 清理记录

- 迁移前：`tests/acceptance/` 下 11 个 TC 目录、`fixtures/fixtures.go`、`page/page.go`。
- 已删除（替代单测/契约已接管）：`STORAGE-TC-1/169/170/171/172`、`KOSD-TC-155` 共 6 个目录。
- 保留：`volume-purge`、`application-deletion`、`migration-succeeded`、`migration-phase-failures`、`migration-cleanup`、`component-uninstall` 六个行为目录，由 `make acceptance` 在 envtest 1.37.0 上执行，CI 有独立步骤与缓存。目录、文件与函数使用行为名，TC 编号只在包注释与本文件中追溯。
- 共享夹具：`page/` 保留并由 `component-uninstall` 实际调用（页面 HTTP 读取、产物打包与装载）；`fixtures/` 在 `STORAGE-TC-1` 迁移后没有调用方，已随本改动删除，`grep -rn 'tests/acceptance/fixtures'` 为零命中。
- 环境依赖：保留下来的验收用例需要 envtest 提供的 `kube-apiserver` 与 `etcd`；`make test`、`make cover` 仍是纯单测，不下载、不启动任何外部二进制。`SHA512SUM` 可覆盖（默认 `sha512sum`；无该命令的主机用 `SHA512SUM='shasum -a 512'`），冷缓存解包仍校验已发布摘要。
- 检索：改动前 `grep -rn 'tests/acceptance/fixtures'` 只剩已删除的 `STORAGE-TC-1` 一处调用；`page` 无调用方。改动后两条检索分别为零命中与仅 `component-uninstall` 一处导入；`make test`/`cover` 不引用它们。
- 基线 CI 事实：`4324dd5` 的 workflow 有 `Acceptance suite` 步骤并在 run <https://github.com/tsic404/kos-storage/actions/runs/47270426272/job/144831428397> 为 success，所以旧套件确实执行过；本次改动把其中已被单测/契约接管的 6 个目录删除，保留 5 个未接管的旧用例，并新增 `component-uninstall` 贯通实际删除。
- 清理确认：需 Lynx 对保留项与删除项的等效映射裁决；评审结论（Radian）与本次裁决记录是同一条链上的确认。

## 取证

- 覆盖（两版同一命令、同一 362 分母）：base `4324dd5` 82/362 = 22.65%，本轮 head 329/362 = 90.88%；`make cover` 最后一行打印 `coverage: <covered>/<total> statements = <pct>% (threshold <min>%)`，默认 80% 退出码 0。
- 同门禁应用到基线：基线没有 `cover` target，因此不改写基线分支；用本轮拆出的 `make cover-check COVERAGE_FILE=base-coverage.out` 对基线 profile 运行与 `make cover` 完全相同的阈值比较和零语句包防护。基线 profile 由上面同一 `go test` 命令在 `4324dd5` 生成（`base-coverage.out`）。
- 阈值失败（当前 head）：`make cover COVERAGE_MIN=95` 打印 `coverage: 329/362 statements = 90.88% (threshold 95%)` 与 `coverage below 95%`，退出码非零。
- 零命中计入：临时加入一个无测试、含 1 条语句的包 → `329/363 = 90.63%`（命中不变、分母 +1）。
- 防漏源兜底：临时加入一个只有文档、无语句的包 → `production packages with no measured statements: …/tools/blank` 并失败。
- 弱断言定向失败（临时改动均未提交，逐条命中对应断言；本轮 head 证据见 PR）：
  - 六阶段顺序（`stageOrder` 的 `Copy`/`Verify` 对调）→ `stage 2 = "Verify", want "Copy"`；
  - 失败后同卷字段（`windowOf` 丢掉 `Duration`）→ `want the requested 30m readable after the failure`；
  - 动作路由（`pathMigrations` 改成 `/api/v1/resources/VolumeMigrationJob` 或把 `volume={name}` 改成 `volume=notvolume`）→ `path = "…", want exactly "…"`；
  - `Verified=False` 原因（`conditionsOf` 丢弃 `Verified`）→ `want the stored Verified condition`；
  - 撤除比较（负向对照：与「已安装」而非「安装前」的 registry 比较）→ `pages = [{ID:sample …}], want [{ID:sample …} {ID:storage …}]`；
  - 摘要拒绝（不发坏摘要）→ `want "Unavailable" with "DigestMismatch"`；
  - 组件撤除、页面贡献断言（临时只把页面断言的数据源换成删除前结果，组件不存在检查保留）→ `page "storage" served = true, want false`；
  - 组件撤除、页面入口断言（临时只把控制面投影换回删除前安装，其余断言仍读删除后结果）→ `read the uninstalled page = 200 …, want an absent page`；
  - Cleanup 源 PVC（临时把被断言的 UID 取自目标 claim）→ `the source claim was replaced: uid "…", want "…"`；
  - Cleanup 单一事件（临时追加一个同因释放事件）→ `the repeated Cleanup recorded 2 release events, want the original one`。
- CI：`.github/workflows/ci.yml` 依次执行 `make lint`、`make test`、`make acceptance`（envtest 缓存）、`make contract`、`make cover`、`make package`，每一步都是 Makefile 入口，未接入的用例无法靠遗漏通过。

## 验证归属

- 本仓单测：页面条目投影（设备事实、存储类、Provider、卷与快照、使用率、备份状态、删除与迁移入口）、原生绑定的实际策略回退、迁移阶段与回滚结果、只读原因与角色裁剪、扩展清单与打包命令。
- 契约入口：打包产物经 `extension.Evaluate` 的装载、禁用、保持删除、移除、重装与摘要不匹配拒绝；实际删除后的页面撤除、注册清空与 UID 无残留由 `tests/acceptance/component-uninstall/` 在 envtest 上贯通，finalizer/残留/保留的细节仍由 kosd 的 Gate 单测判定。
- 保留验收：`volume-purge`、`application-deletion`、`migration-succeeded`、`migration-phase-failures`、`migration-cleanup`、`component-uninstall` 中 kosd 尚未接管或需要真实 API server 的可观察判据，在 envtest 上执行并接 CI。
- 跨仓归属：purge 令牌、应用删除保留、迁移六阶段执行与清理的已接管部分归 kosd，本仓不复制其单测；组件删除后的页面撤除、注册清空与 UID 无残留由本仓验收判定。
