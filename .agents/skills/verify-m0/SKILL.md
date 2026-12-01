---
name: verify-m0
description: >-
  Runs end-to-end M0 and A01-A08 acceptance verification for ResearchAI, including
  Go and RAG unit tests, temporary-DB dual-service verification (tests/e2e/m0.py),
  and frontend Playwright acceptance tests. Use when verifying a milestone, release
  candidate, or cross-service changes.
---

# M0 与全栈验收流程

## 执行步骤

1. **静态检查与单元测试**
   ```sh
   cd backend-go && CGO_ENABLED=0 go vet -mod=readonly ./...
   make test
   make compose-config
   ```

2. **构建二进制与前端产物**
   ```sh
   mkdir -p .runtime
   cd backend-go && CGO_ENABLED=0 go build -mod=readonly -o ../.runtime/server ./cmd/server
   cd backend-go && CGO_ENABLED=0 go build -mod=readonly -o ../.runtime/migrate ./cmd/migrate
   cd frontend && npm run typecheck && npm run lint && npm run test && npm run build
   ```

3. **运行双服务端到端验收（`tests/e2e/m0.py`）**
   - 确认离线 Embedding 模型目录路径（例如本地 `.env` 中的 `EMBEDDING_DIR` 或服务器上的 `/data/ztoya/ResearchAI/indexes/models`）。
   - 执行隔离临时库验收（覆盖 PDF 解析、ONNX/Chroma + BM25 检索、课题 A/B 隔离、引文核验、幂等重放、缓存失效及 RAG 断开降级）：
   ```sh
   python3 tests/e2e/m0.py \
     --server .runtime/server \
     --migrate .runtime/migrate \
     --embedding-dir <EMBEDDING_DIR>
   ```
   - 若存在项目虚拟环境，使用 `.runtime/venv/bin/python` 替代 `python3`。

4. **运行前端 Playwright 验收（A01–A08 Mock 基线）**
   ```sh
   cd frontend && npm run test:e2e
   ```

## 输出与验收判定

- 汇总每项命令的退出状态；`tests/e2e/m0.py` 须打印 `M0 verified:`，Playwright `e2e/acceptance.spec.ts` 全部通过。
- 任一环节失败时，定位对应的 A01–A08 验收项并给出复现命令与日志摘要。
