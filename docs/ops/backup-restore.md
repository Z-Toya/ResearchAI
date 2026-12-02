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

### 3.1 三个可靠性约定（有回归测试守着）

| 约定 | 为什么 |
| --- | --- |
| 每次备份用**独立文件名**（时间戳 + 进程号 + 随机数） | 只精确到秒时，同一秒连跑两次会写出同名文件，前一份被覆盖，最后只剩一份数据 |
| 先写隐藏临时文件（`0600`），打包与成员校验通过后再**原子改名** | 中途失败或并发执行不会留下"看起来像归档、其实内容不全"的文件 |
| `DB_DRIVER` 必须是 `sqlite`，否则**报错退出** | 配了 PostgreSQL 但目录里还留着旧 SQLite 文件时，脚本会"成功"备份到旧数据，让人误以为业务库已备份 |

## 四、恢复

```bash
scripts/restore.sh backups/researchai-20261201-210000.tar.gz
scripts/restore.sh <归档> --target $DATA_ROOT   # 恢复到别处做对照
scripts/restore.sh <归档> --no-safety                       # 跳过恢复前安全备份
scripts/restore.sh <归档> --no-start                        # 只还原文件，不拉起服务
```

脚本遵循"**先验证、后替换**"，任一步失败就停，并把现场留在可解释的状态：

1. 解开归档 → **核对 SHA256SUMS**；校验不过直接拒绝，**连目标目录都不问**
2. 在临时目录**先把归档内的库验一遍**：`integrity_check`、`projects` 表存在、课题数 > 0
3. 在临时目录**先把原件与索引解开校验**，确认结构正常
4. 解析目标目录 —— 坏归档在这一步之前就已经被挡掉了
5. 对**本次真正会被覆盖的目录**做安全备份（把 `DATA_ROOT`、`SQLITE_PATH` 显式传给备份脚本，不让它自己猜默认目录）
6. 停服；**停服失败立即退出**，目标库、PDF、索引一个字节都不动
7. 替换：先把旧数据挪到 `.restore-aside-*`，再写入新数据；中途失败自动回滚
8. 用真实路径再验一次库；不通过同样回滚
9. 拉起服务并轮询 `/health`（每次探测 5 秒超时）——**重试用尽就是失败，不再打印"恢复完成"**

**退出码**（部署脚本与值班脚本依赖它判断要不要回滚）：

| 码 | 含义 |
| --- | --- |
| 0 | 成功，服务健康 |
| 1 | 前置检查失败（参数、文件、解释器） |
| 2 | 校验或安全备份失败（**目标未改动**） |
| 3 | 替换失败，**已回滚** |
| 4 | 数据已恢复但服务未健康（数据可用，可安全重试） |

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
| `POST /qa/stream` | HTTP 可能仍是 200，但 SSE 末帧 `done` 必须是 `status=failed` 且 `code=50201`。超时、半路挂住、或返回 `completed` 都算不合格 |

脚本每次用**独立请求号**，并从已索引文献里挑课题，避免被幂等逻辑拦成 409 而测不到真正的降级路径。

### 5.3 回归测试（改脚本后必须跑）

```bash
python tests/ops/test_ops.py        # 16 条断言，约 1 分钟，不需要 docker
```

用桩程序顶替 `docker` / `npm`，用进程内的假服务端顶替后端，覆盖：篡改归档、空库归档、停服失败、`--target` 安全备份、健康检查持续 503 / 最后一次成功、备份同名竞态、`DB_DRIVER=postgres`、断网演练的三种 SSE 终态、部署端口与前端产物回滚。

### 5.4 演练记录表（打印或复制到周报里）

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
