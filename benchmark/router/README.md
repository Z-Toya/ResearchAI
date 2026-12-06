# 成员 5 离线调度验证

本阶段不接入新模型，不调用现有真实模型。测试对象是规则分类、任务意图优先级、歧义提示、规划 Token 预算与参考费率公式。模型答案质量、真实时延、吞吐和实际降本须在全员合并后另行评测。

页面按用户任务分工：调用流程页只展示简要流程、任务输入、推荐通道及简短理由；成本测算页提供任务类型和调用次数的简略估算。Token 预算、原始分数和全通道费用数据仍可通过规划接口供开发测试使用，不在调用流程页展开。历史用量、理论估算、Mock 分开展示，历史明细和计算口径默认折叠。

## 命令

在 `backend-go` 目录运行：

```powershell
$env:CGO_ENABLED = '0'
go test -mod=readonly ./internal/router ./internal/handler
go test -mod=readonly ./internal/router -run '^$' -bench BenchmarkOfflineRoutePlan -benchmem
```

新增用例位于 `internal/router/planner_test.go` 与 `internal/handler/router_planning_test.go`。测试使用配置费率和 `FakeRouter`，验证分析前后模型调用次数和账单行数均为零，包括拒绝 `planning` 与 `dry_run=false` 同时提交。

浏览器测试位于 `frontend/e2e/router-planning.spec.ts`。Mock 页面只提供标明身份的固定规则示例；真实离线判定以 Go 规则引擎为准。

## 规划接口

沿用 `POST /api/v1/router/simulate`，额外传入 `planning`：

```json
{
  "scenario": "case-code",
  "prompt": "编写 Python 绘图代码并对比实验结果",
  "dry_run": true,
  "planning": { "context_tokens": 2000, "output_tokens": 512, "context_window": 8192 }
}
```

预计输入 = 任务文本粗估 Token + 用户规划的资料 Token + 256 提示词开销；输入预算 = 规划窗口 - 预计输出 - 256 安全余量。粗估采用中文汉字数加其他字符数除以四向上取整，不是模型 tokenizer。超预算只产生建议，不实际裁剪资料或生成摘要。

费用 = `(预计输入 × 输入单价 + 预计输出 × 输出单价) / 1,000,000`。全部通道用相同预算计算，标注配置费率版本；不得把费率差异当成相同质量下的实测节省。缓存命中、引用正确性和模型容量均未在此离线流程中验证。

这份说明仅支持本次新增离线测试，不构成对早期报告中 `live_routing_bench.py` 或历史收益数字的复核。
