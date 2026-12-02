# ResearchAI 评测数据集规范（Benchmark Datasets）

本目录由成员 4 维护，定义面向 ResearchAI（智研导航）多课题检索、防编造溯源与模型路由分流的 **40 题标准评测集**结构、Schema、校验脚本与标注样例，供组长 `benchmark/runner/` 自动化评测与比赛复现使用。

## 1. 语料与多课题设置

- **语料规模**：30–50 篇可公开获取的学术论文 PDF（如 arXiv / ACL / EMNLP / MICCAI / IEEE 开放获取论文），不提交受版权限制的闭源文献。
- **跨课题分组**：按学科划分为 2–3 个独立测试课题，用于验证检索与缓存的严格课题隔离：
  - `proj_nlp`：低资源检索增强问答与轻量重排序（NLP / IR）
  - `proj_med`：跨模态医学影像小样本分割（CV / Medical Imaging）
  - `proj_comm`（可选第三课题）：面向 6G / 无线通信的轻量化信道估计与抗干扰

## 2. 40 题四类题型配比

完整正式数据集须满足以下精确题量分布（`validate_dataset.py --strict-40` 强制校验）：

| category 枚举 | 中文含义 | 目标题数 | 期望路由通道（`expected_tier`） | 核心考察点 |
| --- | --- | ---: | --- | --- |
| `retrieval_classify` | 分类检索 / 单点事实核验 | 15 | `light` | 页码精确命中、摘录核验、高频低成本分流 |
| `long_extract` | 长文条件抽取 / 多篇对比 | 10 | `long_context` | 数据集规模、算力条件、原文未提及超参防编造 |
| `complex_reasoning` | 复杂归因 / 实验对照推理 | 10 | `reasoning` / `code` | 跨文献与实验版本综合归因、单变量对照分析 |
| `cross_project_distractor` | 跨课题干扰题 | 5 | `light` / `long_context` / `reasoning` | 严禁召回或引用 `forbidden_project_keys` 内的文献 |

## 3. 目录文件说明

- `schema.json`：题目集 JSON Schema（Draft 2020-12），规定每道题的必填字段、枚举范围与 `gold_citations` 结构。
- `sample_questions.json`：覆盖全部 4 类题型的完整标注样例（含“原文未提及”陷阱题与跨课题干扰题），供 `benchmark/runner/` 先行联调；待 30–50 篇公开 PDF 语料定稿并跑完真实解析后，按相同结构扩充至 40 题（`questions_v1.json`）。
- `validate_dataset.py`：零第三方依赖 Python 校验脚本。

## 4. 校验命令

```sh
# 校验样例模板（检查结构、题号唯一性、字段与跨课题约束）
python3 benchmark/datasets/validate_dataset.py benchmark/datasets/sample_questions.json

# 校验正式 40 题数据集（额外强制检查 15/10/10/5 配比与总数 = 40）
python3 benchmark/datasets/validate_dataset.py --strict-40 benchmark/datasets/questions_v1.json
```
