# kos-storage

KOS 系统应用：存储视图。面向在 KOS 桌面查看卷、Provider、使用率、备份状态与迁移结果的集群使用者。

- 交付形态：独立扩展包，装成系统组件；只贡献存储页与它的两个入口，无对象类、控制器、能力、设置项与窗口应用。
- 页面：面板页 `storage`，按 `KOSD-C-53` 标注每项来源类型与来源；只读项给出只读原因。
- 设计条款：内部设计仓 `tsic/kos-design` 的 `kos-storage/`（需访问权限；不是公开上手前提）。

## 边界

- 只读存储对象与指标，发起迁移与删除前确认。卷的创建、扩容、删除保护与迁移由 kosd 执行；本项目不创建或删除 PVC。
- 不读写卷内数据（KOSD-NG-10），不实现存储后端、CSI 或 RAID/ZFS。
- 删除与迁移入口按会话角色与所有权裁剪：Owner 可写全部，Member 只写自己的卷，Guest 只读。

## 当前交付与限制

- 存储页展示设备与策略、卷与阶段、使用率、备份状态与最近演练；指标源未接入时使用率标为不可测量并给出原因，不呈现零用量。
- 迁移阶段与失败回滚结果按控制面记录呈现；本仓不执行迁移，也不提供绕过 kosd 的卷写路径。
- 页面没有 UI 资产，是服务端数据投影；不提供 HTML/JS/CSS 客户端。

## 前置

- 打包与自测：Go（模块语言版本见 `go.mod`）、`make`。
- 装载与查看页面：可用的 KOS 集群（kosd 控制面与桌面）、可登录账号；要有卷对象（或空集群）与所需读取权限。
- 包由下面的命令在本机构建；合入 `main` 或推送 `v*` 标签后，CI 的 `publish` 作业把同一包与 `.digest` 发布到 `ghcr.io/tsic404/kos-storage`（标签 `main`、`sha-<提交短码>` 或标签名），可用 `oras pull ghcr.io/tsic404/kos-storage:<tag>` 取回。

## 打包（本机实测）

```sh
make package
```

输出 `dist/kos-storage-1.0.0.tar.gz` 与同名 `.digest`，命令打印包摘要。2026-12-11 在本机实测：`sha256:15da013e4dd6486d513f04912a6d8be2b681d33d6d4761c81eb9df7e2bb4894a`。包结构固定为 `manifest.json` 与 `digest` 两个条目；同一输入产出同一结构。

需要声明文档时另加 `-install-doc`：

```sh
go run ./cmd/kos-storage-package -out dist -install-doc dist/kos-storage.json
```

本次实测输出 `install dist/kos-storage.json`，声明文档摘要 `sha256:039ff9f0fe968db91073c82cd4e49e39861cf9a6905c831a539057b870003d8c`。该文件是声明文档，当前控制面的系统组件安装路径按包档案与摘要校验；两者的关系见[参考](docs/reference.md#装载输入)。

## 入口与观察终点

E5 共通的包投递、组件创建、激活确认与清理只由 kosd 维护，唯一公开操作入口是 [kosd「扩展装载」](https://github.com/tsic404/kosd/blob/main/README.md#扩展装载)。本页不复制这些步骤：按该指南核对适用的 kosd、桌面与本应用制品版本、依赖和包摘要，只在已授权、隔离且可复位的测试集群操作；没有同版安全步骤、授权或环境前置时停止装载与删除，并记录缺项与未执行步骤。

本应用制品与前置：

- 制品：`make package` 输出 `dist/kos-storage-1.0.0.tar.gz` 与同名 `.digest`，命令打印包摘要 `sha256:15da013e4dd6486d513f04912a6d8be2b681d33d6d4761c81eb9df7e2bb4894a`；`-install-doc` 另出的 `dist/kos-storage.json` 是声明文档，不是系统组件的装载输入。
- 依赖与适用版本：kosd 卷、迁移与备份对象及页面服务、桌面；目标框架范围 `>=1.1 <2.0`。
- 角色与样本：Owner/Member/Guest；合成卷、合成 `BackupPolicy`、预置失败迁移记录。
- 桌面入口：存储面板。

装载后按以下路径观察：

1. 空集群：打开存储页，设备与策略、卷与阶段条目给出空列表与说明，页面不报错。
2. 有合成卷：在同一存储页的「卷与阶段」条目按命名空间与名称定位该卷行，读取阶段、容量与期望/实际存储类；该行不含备份策略引用，也没有独立的卷详情入口。
3. 预置一条失败迁移后，在同一卷行的 `migration` 辨认 `failure.stage` 与 `failure.reason`；失败尝试的回滚在 `rollback.outcome`（预检失败为 `not-needed`，其余为 `rolled-back` 或 `failed`）。无写权限时删除与迁移目标列表为空或不含该卷，不需要发送写请求。
4. 「备份状态与最近演练」条目单独按预设名称核对合成 `BackupPolicy` 及其最近运行与演练，不要求它是该卷行的关联策略。
5. 「使用率」仅在未接入卷指标源或查询失败时标为不可测量并给出原因；接入成功时给出按卷样本。样本是否覆盖全部节点不是存储页的判定条件。
6. 删除卷与迁移卷入口只对 Owner 或拥有该卷的 Member 出现；核对页面时只读，不触发删除或迁移。

贡献退场（停用或卸载后页面与入口撤下）由 kosd 指南的恢复与清理负责，本页只陈述预期可观察结果，不复述步骤。

**已验证**：2026-12-11 该包档案通过当前控制面的包校验（`extension.Read` 与 `Package.Verify`，摘要一致）；未在集群装载。

**未验证**：真实集群的装载与同页观察未执行。缺前置：已授权的隔离测试集群（kosd 控制面与桌面）、控制面读取包目录与创建 `SystemComponent` 的权限、可登录账号、合成卷、合成 `BackupPolicy` 与预置失败迁移。本环境只有 `kubectl` 而无集群上下文；不以契约用例或静态阅读代替该终点，也不为验证文档删除或迁移真实卷。
## 只读安全路径

只读浏览不修改任何对象；删除与迁移入口需要确认，实际卷生命周期由 kosd 执行。核对页面只需要读取权限；不要为验证文档删除、迁移或清理真实卷。

## 构建与测试

```sh
make build        # go build ./...
make lint         # gofmt 检查 + go vet
make test         # 包内单测（./pkg/... ./cmd/...），无集群、无外部二进制
make contract     # 打包产物经内核装载路径的契约用例
make acceptance   # 保留的验收用例（需要 envtest 提供的 kube-apiserver 与 etcd）
make cover        # 单测覆盖率达到 80% 才通过（COVERAGE_MIN 可调）
```

单测与旧验收项的映射、覆盖率口径、保留项与取证记录见 [TESTING.md](TESTING.md)。

## 文档

- [参考：模块、打包与装载细节](docs/reference.md)
- [测试与验收迁移记录](TESTING.md)

## 兼容旧链接

以下章节的内容已迁入本仓文档；原锚点保留在此，存量链接可继续定位到新章节。

- <a id="模块"></a>[模块](docs/reference.md#模块)
- <a id="打包与装载"></a>[打包与装载](docs/reference.md#打包与装载)
- <a id="依赖"></a>[依赖](docs/reference.md#依赖)
