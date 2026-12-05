# 合并请求说明

> 提交前请确认：`git branch --show-current` 显示的是 `dev` 或 `feat/*`，**不是** `master`。
> 本地先跑一遍门禁：`make ci`（含前端：`make ci-full`）。

## 改动范围

<!-- 勾选涉及的模块，方便组长分派审查与评估回归面 -->

- [ ] 平台与课题空间（鉴权 / 权限 / 总览 / 部署 / CI）
- [ ] 科研规划与排期（成员 2）
- [ ] 文献入库与检索（成员 3，含 rag-python）
- [ ] 阅读笔记与实验证据（成员 4）
- [ ] 模型调度、问答与推荐（成员 5）
- [ ] 前端
- [ ] 仅文档 / 注释

## 做了什么

<!-- 用条目列出实际行为变化，避免"更新代码""修复 bug"这类无信息描述 -->

-

## 是否修改共享文件

共享文件（`contracts/`、`backend-go/migrations/`、`backend-go/internal/model/`、`backend-go/internal/service/interfaces.go`）的改动需单独 PR 并由组长审批。

- [ ] 本次**未**涉及共享文件
- [ ] 涉及共享文件，已单独提交并在下方说明契约影响

契约影响说明：

## 验证

<!-- 勾选并贴出关键命令的退出状态 -->

- [ ] `make check-contracts`
- [ ] `make check-docs`
- [ ] `cd backend-go && CGO_ENABLED=0 go vet -mod=readonly ./... && CGO_ENABLED=0 go test -mod=readonly ./...`
- [ ] `python3 -m pytest -q rag-python/tests`
- [ ] `cd frontend && npm run typecheck && npm run lint && npm run test`
- [ ] `make compose-config`

## 关联验收项

<!-- 对应文档 03 的 A01–A08；没有就写"无" -->

- [ ] A01 多课题隔离
- [ ] A02 真实 PDF 解析与回跳
- [ ] A03 批注笔记与私有边界
- [ ] A04 规划硬门槛与评分
- [ ] A05 溯源问答与结论沉淀
- [ ] A06 实验版本与报告冻结
- [ ] A07 师生跨端协同
- [ ] A08 分流、主备与计费

## 风险与回滚

<!-- 影响面、是否需要迁移、出问题怎么退 -->

-
