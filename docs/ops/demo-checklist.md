# 演示前检查清单

> 演示不是"把功能全上"，是**不留空白、不翻车**。这份清单按时间倒排，照做即可。
> 命令里的 `{{BASE_URL}}` 换成当次实际地址；不要写进任何文档。

## 一、T-60 分钟：环境与数据

| 检查 | 命令 / 操作 | 通过标准 |
| --- | --- | --- |
| 服务健康 | `curl -s {{BASE_URL}}/health` | `{"db":"ok","rag_service":"ok"}` |
| 三角色可登 | 依次登录 `student_lin` / `mentor_zhu` / `admin` | 都能进，且各自只看到自己的菜单 |
| 数据完整 | `curl -s -H "Authorization: Bearer <JWT>" {{BASE_URL}}/api/v1/projects` | 课题 A/B 都在，文献数、实验数合理 |
| 备份已完成 | `scripts/backup.sh` | 产出归档；把路径记在纸上 |
| 检索可用 | 提问一次，看是否返回引用 | 有 `citations` 且页码非空 |

> 备份这一步**每次演示前都要做**，不是走形式：演示中任何误操作都能靠它回到半小时前。

## 二、T-30 分钟：门禁与就绪率

| 检查 | 命令 | 通过标准 |
| --- | --- | --- |
| 交付状态 | `python scripts/readiness.py` | 记下"已实现 X / 57"这个数，心里有数 |
| 验收清单 | `python tests/e2e/acceptance.py --base-url {{BASE_URL}}` | 无 FAIL；SKIP 的数量就是"待演示时不能说已支持"的模块 |
| 断网降级 | `scripts/offline_drill.sh` | 课题浏览仍可用，问答明确报错 |

`readiness.py` 的输出同时写进 `frontend/public/readiness.json`（部署时自动生成），前端据此决定哪些模块显示"演示数据"。

## 三、T-5 分钟：现场五连检

1. **刷新即回登录页？** 用无痕窗口打开，避免旧 token 干扰。
2. **大屏模式**：`{{BASE_URL}}/student/<课题ID>/workspace?embed=1`，确认侧栏与顶栏隐藏、字号放大。
3. **投影分辨率**：按 1920×1080 检查一次，别在现场才发现要滚动。
4. **断网兜底开关**：确认 `LLM_MODE` 为 `mock` 时问答仍能出内容（界面标注"模拟"），这是断网时唯一体面的退路。
5. **讲稿对齐**：讲到哪里、点哪个页面、看哪一行数据，三样对得上。

## 四、前端降级约定（给前端同学的接口）

`frontend/public/readiness.json` 的结构：

```json
{
  "summary": { "total": 57, "implemented": 13, "placeholder": 44, "ratio": 22.8 },
  "routes": [
    { "method": "POST", "path": "/api/v1/projects/:id/papers",
      "access": "student", "owner": "成员3", "implemented": false, "status": "501 占位" }
  ]
}
```

用法建议（三行就能接）：

```ts
const readiness = await fetch('/readiness.json').then(r => r.json())
const ready = (method: string, path: string) =>
  readiness.routes.find(r => r.method === method && r.path === path)?.implemented ?? true
```

渲染规则：

| 情形 | 界面表现 |
| --- | --- |
| `implemented: true` | 正常渲染 |
| `implemented: false` | 顶部一条浅灰提示条「该模块为演示数据，接口开发中」，内容照常展示（用样例数据），**不要显示红色报错** |
| 接口运行时返回 `50101` | 与上一条一致，避免"后端开发中"这种面向开发者的措辞出现在评委面前 |

## 五、故障 Plan B

| 故障 | 现场处置 |
| --- | --- |
| 整站打不开 | `scripts/deploy.sh --rollback`；同时切到本地备份的静态录屏继续讲 |
| 检索/问答报错 | 按断网口径讲："检索服务独立部署，现在演示的是课题浏览与规划部分"——不要现场调试 |
| 登录失败 | 换备用账号；确认时间同步（JWT 有时效） |
| 页面整块 501 | 说明"该模块在演示数据模式下展示"，转到已就绪模块 |
| 数据被改乱 | `scripts/restore.sh <最近归档>`，两分钟回到备份点 |

## 六、答辩口径（三句话，背下来）

1. **隔离**：所有课题级请求以路径为主标识，路径与请求头不一致直接拒绝；SQL、向量索引、文件目录三层都按课题分区，跨课题访问返回 40301。
2. **权限**：导师看不到学生的批注、笔记与草稿（40302），只能读已同步实验与已提交报告；权限规则以一张表集中定义，逐条有单元测试。
3. **可恢复**：业务库在线热备、归档带校验和、恢复后自动校验行数；断网时课题浏览不受影响，依赖检索的接口明确报错而不是挂住。
