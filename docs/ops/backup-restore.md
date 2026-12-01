# 部署、备份与恢复手册

> 面向运维值守与展区保障。所有命令在**仓库根目录**执行，服务器上默认是 Linux。
> 三个脚本都不依赖额外工具：`bash` + `curl` + `docker compose` + `python3`（用它的 `sqlite3` 模块做在线热备）。

## 一、为什么要有这套东西

比赛现场只有三种事故会让分数瞬间归零：

| 事故 | 没有这套东西 | 有这套东西 |
| --- | --- | --- |
| 服务器崩了、镜像起不来 | 现场重装，二十分钟起步 | `scripts/deploy.sh --rollback`，两分钟回到上一版 |
| 数据库被误删 / 迁移写坏 | 数据没了，只能重新演示一遍录屏 | `scripts/restore.sh <归档>`，五分钟回到备份点 |
| 现场断网、检索服务挂掉 | 整站转圈，评委以为系统崩了 | 课题浏览照常，依赖检索的接口明确报错，界面有话说 |

## 二、速查

| 场景 | 命令 |
| --- | --- |
| 部署（含备份、构建、健康门禁） | `scripts/deploy.sh` |
| 只更新后端与 RAG 镜像 | `scripts/deploy.sh --skip-frontend` |
| 回滚到上一次部署前 | `scripts/deploy.sh --rollback` |
| 备份 | `scripts/backup.sh` |
| 恢复 | `scripts/restore.sh backups/researchai-<时间戳>.tar.gz` |
| 断网演练 | `scripts/offline_drill.sh` |

## 三、备份

```bash
scripts/backup.sh                 # 输出到 backups/
scripts/backup.sh --dry-run       # 只看计划，不落盘
BACKUP_DIR=/mnt/nas/ra scripts/backup.sh   # 备份到异地挂载盘
scripts/backup.sh --keep 14       # 保留最近 14 份（默认 7）
SKIP_INDEXES=1 scripts/backup.sh  # 跳过索引（体积小很多，恢复后需重建检索）
```

**备份内容**

| 内容 | 说明 |
| --- | --- |
| `db/<库名>.db` | 用 SQLite 在线备份 API 做的**热备**，服务运行中也能得到一致快照，并当场做 `integrity_check` |
| `uploads.tar.gz` | PDF 原件，恢复后引用页码才能回跳 |
| `indexes.tar.gz` | Chroma 向量库 + BM25 语料 + 离线 embedding 模型（可用 `SKIP_INDEXES=1` 跳过） |
| `env.snapshot` | 当时的环境变量快照（**含密钥**，归档权限被设为 `0600`） |
| `MANIFEST` | 时间、主机、提交号、库大小等元信息 |
| `SHA256SUMS` | 每个文件的校验和，恢复前会逐项核对 |

**保留策略**：默认保留最近 7 份，超出按时间清理最早的。

> 归档里含 `.env`（JWT 密钥、内部服务令牌）。**不要把 `backups/` 提交进仓库，也不要发到群里。** 异地备份请落在加密盘或私有对象存储。

## 四、恢复

```bash
scripts/restore.sh backups/researchai-20261201-210000.tar.gz
scripts/restore.sh <归档> --target $DATA_ROOT   # 恢复到别处做对照
scripts/restore.sh <归档> --no-safety                       # 跳过恢复前安全备份
scripts/restore.sh <归档> --no-start                        # 只还原文件，不拉起服务
```

脚本会按顺序做这些事，任一步失败就停：

1. 解开归档 → **核对 SHA256SUMS**，校验不过直接拒绝（防止用坏包覆盖好数据）
2. 对现有数据做一次**安全备份**（避免"越恢复越糟"）
3. 停掉 `go-server` 与 `rag-python`（SQLite 和索引目录不能在写入中被替换）
4. 还原数据库、原件、索引
5. 跑 `integrity_check` 并打印关键表行数（`projects` / `papers` / `paper_pages` / `experiments` / `qa_messages`）
6. 拉起服务并轮询 `/health` 直到 `db` 与 `rag_service` 都 ok

## 五、演练清单

### 5.1 备份恢复演练（建议在 Day 11 做一次，之后每次大改数据结构都做）

| 步骤 | 命令 | 期望 |
| --- | --- | --- |
| 1. 记下基线 | `curl -s {{BASE_URL}}/api/v1/projects -H "Authorization: Bearer <JWT>"` | 记录课题数、文献数 |
| 2. 备份 | `scripts/backup.sh` | 输出归档路径与大小 |
| 3. 制造故障 | 停服务后把库改成空文件（或用 `--target` 恢复到空目录模拟） | `/health` 变 503 或数据明显缺失 |
| 4. 恢复 | `scripts/restore.sh <归档>` | 校验和通过、`integrity_check = ok`、行数与第 1 步一致 |
| 5. 抽查回跳 | 打开一篇文献，点一条引用 | 能翻到对应页码并高亮摘录 |

> 第 5 步是**必做项**：库恢复了但页码回跳失效，等于引用证据链断了，问答的可信度直接归零。

### 5.2 断网演练（建议 Day 12 做，展区前再做一次）

```bash
scripts/offline_drill.sh
```

脚本会停掉 `rag-python`，检查三件事，然后自动拉起：

| 检查 | 期望 |
| --- | --- |
| `/health` | 503，且 `rag_service` 为 `unavailable`（不能还报 ok） |
| `/api/v1/projects` | 200，**课题浏览不受影响** |
| `POST /qa/stream` | 502 或 503，明确失败；返回 200 或直接挂住都算不合格 |

### 5.3 演练记录表（打印或复制到周报里）

| 日期 | 项目 | 执行人 | 结果 | 备注 |
| --- | --- | --- | --- | --- |
| | 备份恢复演练 | | | |
| | 断网演练 | | | |
| | 回滚演练（`deploy.sh --rollback`） | | | |

## 六、已知限制

- **索引可以重建**：`SKIP_INDEXES=1` 的备份恢复后需要重新解析入库；数据库和原件才是不可替代的。
- **`.env` 快照只是"当时的配置照片"**，恢复时不会自动覆盖当前 `.env`（避免把过期密钥灌回去），需要人工比对。
- **单机备份不防整机损毁**：至少保留一份在另一块物理盘或另一台机器上。展区建议带一个 U 盘副本。
- **不要在写入高峰做恢复**：脚本会停服务，恢复期间前端不可用。
- 脚本假设 `DATA_ROOT` 下有 `db/`、`uploads/`、`indexes/` 三个子目录，与 `docker-compose.yml` 的挂载一致。

## 七、常见故障

| 现象 | 排查 |
| --- | --- |
| `backup.sh` 报 `DATA_ROOT 未设置` | 先 `make init-local`，或显式 `DATA_ROOT=<数据根目录> scripts/backup.sh` |
| 恢复后 `/health` 一直 503 | `docker compose logs --tail=100 go-server rag-python`；多半是库版本号与二进制不匹配（`schema_migrations`） |
| 恢复后引用回跳失效 | 检查 `uploads/` 是否还原、`papers.file_path` 是否仍指向存在的文件 |
| 回滚报"镜像不存在" | 上一版镜像被 `docker image prune` 清掉了，只能重新构建对应提交 |
