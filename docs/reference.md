# kos-storage 参考

本页承载从根 README 移出的模块、打包与装载细节。读者入口与最短示例留在 [根 README](../README.md)；测试与验收迁移记录见 [TESTING.md](../TESTING.md)。

## 模块

| 包 | 职责 |
|---|---|
| `pkg/storage` | 存储页声明与读数：设备事实、存储类与 Provider（`STORAGE-C-82`、`KOSD-C-47/48`）、卷与阶段（`KOSD-C-38`）、使用率（指标源未接入时不可测量）、备份状态与最近演练（`KOSD-C-41`）、删除入口（`KOSD-C-39`）、迁移入口与阶段/回滚结果（`STORAGE-C-81`、`KOSD-C-40`）、扩展清单与打包（`KOSD-C-18`、`SDK-C-3/4`） |
| `cmd/kos-storage-package` | 打包与声明文档的生成命令 |

页面按 `KOSD-C-53` 标注每项来源类型与来源；只读项给出只读原因。删除与迁移入口按会话角色与所有权裁剪：Owner 可写全部，Member 只写自己的卷，Guest 只读。

## 打包与装载

本产品是独立扩展制品：清单按 `KOSD-C-18` 声明，只贡献存储页（`STORAGE-C-1`、`STORAGE-C-81`）与它的两个入口，
无对象类、控制器、能力、设置项与窗口应用。权限只给只读范围（内核存储对象与存储类）与所需控制面角色，
不含写入范围；依赖只写框架版本；组件配置结构为空、状态接口为组件条件集；卸载保留语义为删除页面、无可保留数据与外部资源。

打包走 kos-sdk 的唯一路径（`SDK-C-4`），第一方与第三方无差异：

```sh
make package                                              # 等价于下一行
go run ./cmd/kos-storage-package -out dist                # 产出包与摘要
go run ./cmd/kos-storage-package -out dist -install-doc dist/kos-storage.json  # 另出声明文档（不是系统组件的装载输入）
```

包结构固定为两个条目，本产品没有 UI 资产，所以摘要只覆盖清单：

| 条目 | 内容 |
|---|---|
| `manifest.json` | 校验后的扩展清单 |
| `digest` | 包摘要 `sha256:<hex>`，覆盖清单与其全部 UI 资产 |

同一输入产出同一结构：两次打包的包与摘要一致；清单或任一资产变化都会改变摘要。读取受预算约束：
条目数与内容总字节数各有上限，超限的包判为不可读并指出超限项，不返回部分内容。

## 装载输入

系统组件的装载输入是带摘要的包档案（`KOSD-C-17`）：`spec.package.reference` 指向档案地址，`spec.package.digest` 写 `make package` 打印的包摘要。摘要不匹配时组件拒绝装载，声明的页面与入口都不出现；其余产品、内核对象与写者表不受影响。

2026-12-11 实测：`dist/kos-storage-1.0.0.tar.gz` 通过当前控制面的 `extension.Read` 与 `Package.Verify`，读出的标识为 `kos-storage`，摘要与命令打印一致。未在本环境把组件装进集群。

`-install-doc` 另出的 `dist/kos-storage.json` 是声明文档（`storage.InstallArtifact`），不是把包档案换成 JSON 的装载输入：当前控制面的组件安装路径按 gzip 包档案校验摘要，`extension.Read` 对其报「不是 gzip 档案」。声明文档只适用于按声明文档装载的路径；以它装载本产品未验证，不要把它当作当前控制面的 `spec.package.reference` 目标。

## 依赖

- `kosd`：控制面 API、扩展声明与页面框架、卷/迁移/备份对象与验收测试宿主（`github.com/tsic404/kosd`）。
- `kos-sdk`：扩展清单结构与唯一打包路径（`github.com/tsic404/kos-sdk`）。
