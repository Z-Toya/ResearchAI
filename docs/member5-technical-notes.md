# 成员5技术更新：会话、流式用量与数据库回滚

| 项目 | 内容 |
| --- | --- |
| 更新日期 | 2026-12-06 |
| 实现依据 | `ffdbdd1`及其前置提交，接口文档v1.1.2 |
| 实现交付 | `feat/m5-sessions-favorites`已合入`dev`；本次文档分支`feat/m5-technical-notes` |
| 合并请求 | [PR #13](https://github.com/Z-Toya/ResearchAI/pull/13) |
| 本轮范围 | 组长审查提出的数据库回滚、首答停止后重试分会话、截断后用量漏记 |

PR #13已于2026-12-06合入`dev`（合并提交`a0af25f`）。本记录说明代码行为与本地验证结果，不代表已在部署主机运行或完成真实模型效果评测。

## 1. 当前功能与接口基线

当前成员5接口文档覆盖14个接口，数据库版本为v10。会话侧栏支持新建、切换、归档、恢复及逻辑删除；删除会话只写`deleted_at`，保留消息，并阻止读取、重放、续聊与转存已删除会话的回答。

推荐刷新整体替换可见批次；收藏使用独立快照，刷新或移除推荐不影响收藏。点击收藏后停留推荐页并保留筛选条件，不创建论文或排期任务。旧采纳接口兼容保留，与收藏语义分开。

模型调用流程页仅展示任务流程、推荐通道及简短理由，成本测算页提供任务类型与调用次数的简略估算。后台规则和费用方法保持详细定义，见[接口文档第7、8节](api/router.md)。本轮没有接入新模型或开展真实模型降本测试。

## 2. 首次回答停止后重试：保持同一会话

### 2.1 问题与原因

后端在输出正文前已经通过事务创建`qa_sessions`与消息占位；旧前端只从`done`帧获得新会话ID。如果用户在第一轮看到部分正文后停止，`done`可能因断连无法到达，前端再生成时仍未携带`session_id`，后端便会创建另一个同名会话。

会话属于哪一次讨论与请求是否重试是两件事：重试应复用会话ID，同时使用新的`client_request_id`，避免被失败或取消请求的幂等状态拦截。

### 2.2 后端协议与兼容处理

`backend-go/internal/handler/qa.go`在首个及后续`trace`中携带`session_id`和助手`message_id`；重放历史回答时也补入这两个标识。首个trace由现有SSE写出函数刷新，发生在正文delta之前，不改变事件名称和原有步骤顺序。

```text
event: trace
data: {"step":1,"name":"任务识别","status":"done","detail":"light","session_id":"<session_id>","message_id":"<message_id>"}

event: delta
data: {"text":"部分回答正文"}
```

`contracts/sse.json`增加首帧字段示例；前端`QaTraceEvent`将字段定义为可选，以兼容旧服务端没有这些字段的情况。旧客户端可以忽略新增字段，新客户端从最早可用帧读取标识。

### 2.3 前端状态处理

`frontend/src/hooks/useQaStream.ts`在`onTrace`中立即更新`resolvedSessionRef`与流状态的`session_id`，不再依赖done才认领会话。取消时保留已缓冲的正文和已解析会话ID；重新生成使用该ID，并生成新的请求号。

`QaPage.tsx`在生成结束或用户停止后，从流状态中的会话ID定位页面。Hook识别“切换到刚刚确认的同一会话”，保留取消后的状态，不把该路由更新误当作另一段讨论。过期请求的回调仍受AbortController与当前请求身份检查保护。

Mock首个trace同步传递会话标识。新增测试在没有done的条件下执行“首帧→部分正文→停止→页面会话ID更新→重新生成”，核对会话ID不变、请求号改变、部分正文保留。后端测试验证首帧在delta前包含两种标识。

### 2.4 边界

此修复覆盖首帧已经到达、首答正文已开始显示后的停止重试。如果连接在任何标识帧到达前就被取消，客户端仍可能不知道已占位的会话ID；不将这种情况宣称为已通过同会话重试验收。

## 3. 截断回答后继续读取usage，保留失败状态

### 3.1 问题与原因

部分兼容供应商先发送`finish_reason=length`或`content_filter`，再独立发送`choices: []`的usage统计包。旧代码在看到截断标记时立即返回，导致本次真实Token可能被记为未知，历史费用合计也可能不完整；供应商实际扣费不受这个漏记影响。

### 3.2 调整后的读取状态

`backend-go/internal/router/model.go`以`incompleteErr`保存未完成原因，而不是当场关闭读取：

1. 读到`length/content_filter`时保留部分正文，记录不可按临时故障重试的未完成错误，并进入读取尾包状态。
2. 后续包先处理usage；统计包中的`prompt_tokens/completion_tokens`仍可被接收。
3. 截断之后不再向客户端追加任何正文，后续`finish_reason=stop`也不能清除之前的失败。
4. 遇到DONE、EOF或后续错误时返回已收集的usage与未完成错误；继续受原有整轮请求取消和空闲超时约束。
5. 用户主动取消仍按取消处理；没有收到usage时保持未知，不估算补齐，也不把失败改为completed。

正常`stop`后EOF仍可成功；空心跳、`error:null`与合法usage尾包保持兼容。没有结束标记的异常EOF与畸形数据仍按失败处理。

### 3.3 计费与统计语义

日志依旧按每次主/备尝试记录；失败不等于没有产生用量。非Mock且供应商usage完整时，仍按该端点费率折算成本。所有尝试的usage完整才可给出本轮完整合计；任一次缺失则`cost_complete=false`。

```text
单次尝试费用 = (供应商输入Token × 输入单价 + 供应商输出Token × 输出单价) / 1,000,000
```

这与调用前规划估算分开：不拿规划Token替代供应商usage。历史同Token推理参考基线也不是移除缓存或控制答案质量后的实测降本。完整规则表、预算定义、主备计费与缺用量算例仍保留在[详细接口文档](api/router.md)。

### 3.4 回归覆盖

`TestTruncatedStreamDrainsUsageWithoutCompletingOrAppending`覆盖length与content_filter，分别组合usage后DONE、usage后EOF、没有usage、畸形尾包，共8种情况；同时核对不追加后续正文、不丢42/7示例用量、没有usage时不补数、不把终止错误当成可切备的临时失败。

## 4. 数据库v10升级后的完整回滚

### 4.1 为什么只换程序不够

`010_sessions_favorites.sql`新增归档/删除标识、消息错误原因、推荐可见性和收藏表。升级后的库版本为10，旧v9程序会因`unsupported schema version`拒绝启动。只回滚镜像与前端，或者手工把迁移版本改成9，都不是可靠的数据回滚。

### 4.2 部署前固定回滚点

`scripts/backup.sh`增加机器读取参数`--path-file`，仅在归档发布成功后写出归档路径。部署脚本将其固定到`.runtime/rollback-data/`，并在`.runtime/deploy-state`记录`prev_data_backup`，避免普通备份轮转删除该回滚点。

归档包含数据库、原件、索引及可用的私有配置快照。它含敏感数据，应限制访问并与旧镜像和旧页面一起保管。使用`--skip-backup`部署时没有自动数据回滚点。

另修复归档成员校验中的pipefail问题：使用会完整读取tar列表的grep匹配，避免`grep -q`提前关管道触发SIGPIPE，将有效归档误判为缺少成员。

### 4.3 回滚顺序与失败策略

1. 检查部署记录、旧镜像和部署前数据归档是否存在；缺少旧库备份时拒绝仅回滚程序。
2. 调用`restore.sh <归档> --no-start`，先校验归档，在覆盖前为当前数据生成安全备份，再停止写入服务并恢复旧数据库及配套文件。
3. 数据恢复成功后，才切换旧镜像与旧前端，并执行`compose up -d --no-build`和健康检查。
4. 归档、安全备份、停服或恢复失败时非零退出，不启动旧程序；不能把未通过健康检查的结果报告为成功。

回滚将撤回部署后的业务写入；恢复前的安全备份用于保留这些写入。`.env`快照与数据目录外的节点配置不自动覆盖，需人工比对。当前自动化沿用SQLite恢复能力，不支持PostgreSQL自动降级。

```bash
# 正常部署：记录数据库归档、旧镜像、旧页面
scripts/deploy.sh

# 维护窗口完整回滚
scripts/deploy.sh --rollback

# 兼容没有自动归档记录的旧部署点
scripts/deploy.sh --rollback --data-backup <pre_upgrade_archive.tar.gz>

# 先在独立目录演练数据恢复，不停止现有服务
scripts/restore.sh <pre_upgrade_archive.tar.gz> --target <isolated_restore_directory>
```

完整操作边界见[备份恢复与回滚说明](ops/backup-restore.md)。

### 4.4 隔离演练结果与限制

运维测试使用真实001～009迁移SQL创建v9库，部署前备份，再应用010并写入v10数据，随后通过真实备份/恢复脚本回滚。验证恢复后版本为9、v10新增内容消失、旧PDF/页面恢复；恢复前安全备份中保留v10版本数据。还验证缺少旧库归档时保持当前数据不变并拒绝回滚，以及先停服后启动旧程序的调用顺序。

这些测试使用临时目录与真实SQLite文件，但Docker、npm和健康服务使用测试桩。**尚不能替代隔离部署环境中的真实旧镜像启动、业务数据读取和引用回跳验收。**未对线上数据库执行恢复。

## 5. 验证结果与可复现入口

| 检查 | 本轮结果 | 证据或入口 |
| --- | --- | --- |
| Go vet与完整测试 | 通过 | `backend-go`下`CGO_ENABLED=0 go vet/test -mod=readonly ./...`，vet/test分开执行 |
| 前端类型检查、lint、构建 | 通过 | `npm run typecheck`、`npm run lint`、`npm run build` |
| 前端完整单测 | 11个文件、63项通过 | `npm run test -- --maxWorkers=1` |
| 浏览器回归 | 2项通过，Chrome与Mock | `frontend/e2e/sessions-favorites.spec.ts` |
| 运维完整回归 | 27项通过、0失败 | `python tests/ops/test_ops.py`，真实SQL/SQLite、模拟容器 |
| 契约与文档脱敏 | 通过；84条路由、7帧SSE | `python scripts/check_contracts.py`、`python scripts/check_docs_sanitize.py` |

首答取消重试通过Hook测试直接验证，2项浏览器回归验证普通会话生命周期与原地收藏；不把它们混称为浏览器已覆盖所有截断或停止时序。截断后的usage由本地HTTP模拟上游测试，未访问真实供应商。

Windows运维测试修正了PATH分隔符、显式解析Bash以避免误启动WSL、测试桩LF换行及SQLite连接关闭问题。运行前应让Git Bash工具目录位于PATH前部。前端在受限环境中曾出现已有CSV预览测试超时，正常权限下完整重跑63项通过；未修改该无关测试来绕过失败。

本轮没有再次执行真实模型质量、时延、吞吐或收益Benchmark，也没有把纯费率折算当成实际节省。历史报告里缺少可复现脚本与原始结果的数字，不因本轮工程回归通过而获得验证。

## 6. 提交记录与后续验收

| 提交 | 内容 |
| --- | --- |
| `2ef8af7` | 会话/收藏共享契约、模型与v10迁移 |
| `e37ce54` | 会话、原地收藏、流式修复与离线调度实现 |
| `97bd03f`、`7b5fb4d` | 接口文档交付、模板统一、完整调度权重与费用方法 |
| `6538406` | 首个trace会话/消息标识共享契约 |
| `3ac96e8` | 首答停止重试、截断usage读取与接口文档v1.1.2 |
| `ffdbdd1` | 真实数据恢复的部署回滚与隔离运维回归 |

剩余验收：由部署负责人在隔离环境使用真实旧镜像与确定属于升级前的备份，检查恢复后启动、会话读取、文献原件及引用回跳；全员合并后再进行真实模型池联调和可复现质量/费用评测。PR是否已通过CI或已合并，应查看GitHub当前状态，不能用本文本地测试结果代替。
