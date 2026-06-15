# RAG 框架趋势报告：2025-2026

> 最后更新：2026年6月 | 聚焦生产级检索系统的最新演进

---

## 目录

1. [Agentic RAG — 从检索增强到代理驱动的范式转移](#1-agentic-rag)
2. [GraphRAG 演进 — 知识图谱增强检索的轻量化与动态化](#2-graphrag-演进)
3. [RAG 2.0 / Advanced RAG — 超越朴素检索的五种核心模式](#3-rag-20--advanced-rag)
4. [Knowledge Compilation — 从知识检索到知识编译的范式转移](#4-knowledge-compilation)
5. [混合检索最佳实践 — 2026年的四层检索栈](#5-混合检索最佳实践)
6. [RAG 评估框架 — 度量即基础设施](#6-rag-评估框架)
7. [多模态 RAG — 视觉优先的文档检索革命](#7-多模态-rag)
8. [生产级 RAG 模式 — 从 PoC 到企业级的七道坎](#8-生产级-rag-模式)

---

## 1. Agentic RAG

### 核心定义

Agentic RAG 不是一种新的检索算法，而是一个**控制结构的转移**：LLM 从检索结果的消费者变成了检索过程的控制者。传统 RAG 是"检索→生成"的线性管道，Agentic RAG 是一个决策循环——代理自行决定何时检索、检索什么、何时再检索、何时停止。

> "Naive retrieval pipelines are being absorbed into agent runtimes. The question is no longer 'which RAG?' but 'whose orchestrator?'" — bestaiweb.ai, 2026

### 2025-2026 三大驱动力

| 驱动力 | 具体表现 | 影响 |
|--------|---------|------|
| 长上下文模型 | DeepSeek V4-Pro 1M, Gemini 3.1 Pro 2M | 多步检索结果可以一次性喂回模型 |
| 缓存输入定价 | V4-Pro 缓存输入 ~$0.0036/M tokens | 多轮检索循环经济可行 |
| MCP 1.4 (RC, 2026.4) | 标准化工具/服务器发现 | 代理可调用检索工具无需定制胶水代码 |

### 三大框架对比（2026年最新）

| 维度 | LangGraph 1.0 | LlamaIndex Workflows 1.0 | Vectara |
|------|--------------|-------------------------|---------|
| **核心抽象** | 有向状态图 (StateGraph) | 事件驱动异步引擎 | 托管式 RAG + 幻觉防护 |
| **GA 时间** | 2025年10月 | 2025年6月 | 持续迭代 |
| **检索能力** | 需自建/接入 | 原生最优（递归检索、自动合并、多跳） | 内置 Mockingbird-2-Echo（0.9% 幻觉率） |
| **多代理** | 原生支持多节点、条件分支、循环 | SubQuestionQueryEngine + AgentRunner | 子代理 2025 年末上线 |
| **可观测性** | LangSmith 深度集成 | OpenTelemetry 原生 | Agent Traces + 工具输出卸载 |
| **学习曲线** | 较陡（需理解图论/状态管理） | 中等 | 最平（托管服务） |
| **适用场景** | 复杂图工作流、多代理、HITL | 检索密集型管道、文档问答 | 需要幻觉防护的企业场景 |

**2026 年更新**：
- **LangGraph v0.4**（2026.3）：持久化检查点、并行子图执行、MCP 服务器一等公民支持
- **LlamaIndex Workflows 2.0**（2026.3）：Query Pipelines 完全废弃，Workflows 成为唯一编排层
- **Haystack 2.10**（2026.4）：AgenticLoop 成为一等公民组件
- **DSPy 2.6**：优化器生产级稳定，V4-Pro 和 GPT-5.5 适配器
- **Mastra**：TypeScript 原生的 Agentic RAG 框架

### 代理如何决定"检索 vs 推理"

核心机制是**自评分（Self-Grading）**：

1. **检索前判断**：模型评估是否需要外部知识（如 Self-RAG 的反思标记）
2. **检索后评估**：对检索结果打分，低相关则触发重检索或网络搜索
3. **生成后审查**：验证生成内容是否基于检索上下文，不一致则回退

> "The mechanism is fragile in exactly one place: the quality of the agent's self-grading. Get that wrong and every loop makes the system worse." — bestaiweb.ai

---

## 2. GraphRAG 演进

### 市场分裂：两大生产阵营

2026 年，知识图谱 RAG 已分裂为两个方向截然不同的生产阵营：

| 维度 | Microsoft GraphRAG + LazyGraphRAG | HKUDS LightRAG |
|------|----------------------------------|----------------|
| **策略** | 深度优先 | 效率优先 |
| **索引成本** | 完整 GraphRAG 高；LazyGraphRAG = 向量 RAG | 轻量索引 |
| **查询成本** | Global Search 极高（4×10⁴ tokens）；LazyGraphRAG 降 700× | 接近向量 RAG |
| **查询阶段 token 差距** | — | 比 GraphRAG 低 6000×（仅查询阶段） |
| **精度** | 多跳/模糊查询最高 | 农业 54.8% vs 45.2%、法律 52.8% vs 47.2%（作者基准） |
| **适用** | 法律/医疗/金融高精度场景 | 中型市场、CFO 对成本敏感的场景 |

### Microsoft GraphRAG 2025-2026 关键里程碑

| 时间 | 事件 |
|------|------|
| 2024.10 | DRIFT Search 发布——结合全局+局部搜索 |
| 2024.11 | LazyGraphRAG 发布——索引成本降至完整 GraphRAG 的 0.1% |
| 2024.12 | GraphRAG 1.0 发布——开发者体验大幅简化 |
| 2025.3 | 性能优化，全面性/事实准确性超越传统 RAG |
| 2025.3 | 三层搜索模式：Local / Global / DRIFT |
| 2025.5 | 开源版增强图谱检索与推理能力，支持动态更新与定制化摘要 |
| 2025.5 | 三阶段机制强化知识图谱构建与推理 |
| 2025.5 | 支持医学多模态数据处理 |
| 2025.8 | VeriTrail：多步 AI 工作流的幻觉检测与溯源 |
| 2025.6 | BenchmarkQED：RAG 系统自动化基准测试 |
| 2026 | 集成到 Microsoft Discovery + Azure Local |

### GraphRAG 2.0 体系：更轻、更灵、更省

核心演进方向：

1. **Nano-GraphRAG**：抛弃重型图数据库，采用 "NetworkX + SQLite"，图谱完全嵌入应用进程
2. **LightRAG 双层增量索引**：
   - 低阶事实索引：存储具体实体和边，新文档直接增量插入
   - 高阶概念索引：存储社区摘要，新文档只触发局部子图更新
3. **DRIFT Search**：解决"非此即彼"检索难题，结合全局+局部搜索动态
4. **LazyGraphRAG**：无需预摘要，将向量 RAG 的 best-first 和 GraphRAG 的 breadth-first 以迭代加深方式融合

### LightRAG 2025-2026 功能更新

| 时间 | 功能 |
|------|------|
| 2025.01 | MiniRAG 发布（小模型 RAG）、VideoRAG 发布 |
| 2025.02 | MongoDB 统一存储、引用功能 |
| 2025.03 | 文档引用与源归因 |
| 2025.06 | RAG-Anything 多模态集成（PDF/图片/Office/表格/公式） |
| 2025.08 | Reranker 支持（显著提升混合查询性能）、文档删除+自动 KG 重建 |
| 2025.09 | 大规模数据集高效处理 |
| 2025.11 | RAGAS 评估 + Langfuse 追踪 |
| 2026.03 | OpenSearch 统一存储后端、安装向导 + Docker 本地部署 |
| 2026.05 | RagAnything 合并、4 种文本分块策略、角色级 LLM 配置 |

### KAG（蚂蚁集团/OpenSPG）

**定位**：专业领域知识增强生成框架，解决传统 RAG 的根本性局限。

**核心痛点**：
- 向量相似 ≠ 逻辑相关
- 无法多跳推理
- 不支持数值计算
- 幻觉严重、Token 成本极高

**三大核心模块**：
- **KAG-Builder**：离线知识构建（LLMFriSPG 知识表示、互索引）
- **KAG-Solver**：逻辑符号引导的混合推理引擎（规划→推理→检索）
- **KAG-Model**：NLU/NLI/NLG 三维度增强

**五大核心能力**：
1. 面向 LLM 的友好知识表示（LLMFriSPG）—— DIKW 分层
2. 知识图谱与文本互索引
3. 逻辑形式引导的混合推理引擎（图谱推理 + 逻辑计算 + chunk 检索 + LLM 推理）
4. 语义推理与知识对齐
5. 专业领域适配

**生产落地**：2026 年 WPS 365 采用 KAG 架构构建智能知识基座，上线数字员工"小K同学"。

**性能**：hotpotQA F1 相对提升 19.6%，2wiki F1 相对提升 33.5%。

---

## 3. RAG 2.0 / Advanced RAG

### 从 Naive RAG 到 Agentic RAG 的演进图谱

```
Naive RAG → Advanced RAG → Modular RAG → Agentic RAG
   (检索→生成)    (前后优化)      (可重组模块)     (代理决策循环)
```

### 五种核心 Agentic RAG 模式（2026 生产级）

#### 1. Self-RAG（自我反思检索增强）

**核心**：模型在生成过程中插入"反思标记"，评估是否需要检索、检索结果是否相关、输出是否忠实。

**机制**：
- 按需检索：对高置信内容直接生成，对需精确数据的内容触发检索
- 多候选生成：并行生成多个版本，增加最优解概率
- 三个维度自我打分：检索必要性、上下文相关性、输出忠实度

**效果**：幻觉减少 52%

**适用**：法律、医疗、金融等引用准确性至关重要的场景

**实现方式**：2024 年有基于 LLaMA 微调的 Self-RAG 模型；2025 年后，部分大模型（如 Claude Sonnet 4）已在系统层面内建类似反思能力

#### 2. CRAG（纠错式检索增强）

**核心**：检索后、生成前加入评估纠错模块。

**流程**：
- 检索到文档 → 评估器打分
- **高质量**：直接用于生成
- **中等质量**：知识精炼（提取关键、去除冗余）→ 查询分解
- **低质量**：重新检索 或 触发 Web 搜索兜底

**优势**：比 Self-RAG 更易实现，不需要修改大模型本身

**效果**：置信度评分 + Web 搜索兜底，有效降低检索失败导致的幻觉

#### 3. Adaptive RAG（自适应检索）

**核心**：路由器分类查询复杂度，动态分配检索策略。

```
查询 → 分类器 → 简单事实 → 直接检索
                → 复杂多面 → Self-RAG / 多跳
                → 模糊 → CRAG + Web 兜底
```

**本质**：成本优化策略，叠加在其他模式之上

**实现**：小模型或规则系统做查询分类

**风险**：误分类会导致简单问题走昂贵管道，或复杂问题走不足管道

#### 4. ReAct RAG（推理+行动）

**核心**：代理交替进行推理步和检索行动。

**典型推理链**：
"我需要回答 X → 先要知道 Y → 检索 Y → 还需要 Z → 检索 Z → 基于 Y 和 Z，答案是…"

**适用**：多步研究任务、大型知识图谱上的问答

**风险**：可能过度检索，需要精心设计 prompt 防止检索循环

#### 5. Multi-Hop RAG（多跳检索）

**核心**：跨文档信息链追踪——在检索过程中发现新实体，触发额外检索。

**机制**：最多 N 跳，每跳检查"当前信息是否足够回答"

**适用**：需要综合多篇文档的复杂问题

### 模式选择决策树

```
高风险场景（幻觉成本高）→ Self-RAG
知识库可能过时/不完整  → CRAG
查询类型多样          → Adaptive RAG
最优检索策略不确定     → ReAct RAG
需跨文档综合          → Multi-Hop
```

---

## 4. Knowledge Compilation

### 核心范式转移

**传统 RAG**：提问 → 临时检索碎片 → 拼凑答案 → 用完即丢（无积累）

**知识编译**：先编译、再查询——原始资料 → LLM 预处理 → 结构化 Wiki（长期存在）→ 查询时直接读 Wiki

> "Knowledge compilation: the system should not re-derive knowledge from raw documents at every query. Instead, compile knowledge into the wiki as new material arrives, and continuously refine it." — Karpathy, 2026

### Karpathy 的 LLM Wiki 三层架构

```
┌─────────────────────────────────────┐
│  Schema 层 (CLAUDE.md / AGENTS.md)  │  定义 Wiki 结构、命名、工作流
├─────────────────────────────────────┤
│  Wiki 层 (LLM 生成维护)              │  摘要/实体/概念/对比/综述
│  典型规模: ~100 篇, ~40 万词          │  双向链接、索引、更新日志
├─────────────────────────────────────┤
│  Raw 层 (人类策划, 不可变)            │  论文/文章/PDF/代码/数据
└─────────────────────────────────────┘
```

### 三大核心操作

1. **Ingest**：放入 raw/ → LLM 通读 → 提炼要点 → 新建/更新 N 个 Wiki 页 → 更新 index.md + log.md
2. **Query**：读 index.md → LLM 定位相关页 → 加载全文 → 生成回答 → 可归档回 Wiki
3. **Lint**：健康检查——找矛盾、找孤立页面、找缺失引用

### 三个开源实现对比

| 维度 | sage-wiki | llm-wiki | WikiLLM |
|------|-----------|----------|---------|
| **语言** | Go | Python | Python |
| **设计哲学** | 编译器范式 | CLI 与 LLM 完全分离 | Obsidian 集成 |
| **搜索** | BM25 + 向量余弦 + RRF 融合 + 标签加权 + 时间衰减 | 外部搜索工具 | qmd / BM25 + 重排序 |
| **特点** | 单一二进制零依赖、Watch 模式自动重编译、断点续传 | Python CLI 处理所有确定性操作，LLM 零行调用代码 | 查询结果可归档回 Wiki |
| **编译管道** | 5 Pass: diff → 摘要 → 概念提取去重 → Wiki 生成 → 图片处理 | 模块化 CLI 命令 | 4 阶段：采集→存储→结构化→问答 |

### LLM Wiki 的局限与挑战

| 挑战 | 具体表现 |
|------|---------|
| 大规模导入缓慢 | 50 篇论文 → 100-200 次 Claude API 调用，企业级不可承受 |
| 综合品质依赖 LLM | 模型幻觉会写入 Wiki，持续影响后续查询 |
| Schema 设计负担 | 需要反复迭代才能设计出好的 Schema |
| 线性扫描限制规模 | 500 页以上需引入 ANN 索引（FAISS/ChromaDB/Weaviate） |
| 知识冲突 | 多源信息可能产生矛盾，需出处追踪 + 冲突标记 |

### 与传统 RAG 的七维度对比

| 维度 | 传统 RAG | 知识编译 (LLM Wiki) |
|------|---------|-------------------|
| 知识积累 | 无——每次查询从零开始 | 有——持续编译、交叉引用 |
| 维护成本 | 低（但不维护） | 中（LLM 自动维护） |
| 查询质量 | 依赖向量检索质量 | 可直接查询已组织知识 |
| 上下文利用 | 受 chunk 限制 | Wiki 页面天然带上下文 |
| Token 成本 | 每次查询重新推理 | 编译一次，查询低成本 |
| 规模扩展 | 向量库可水平扩展 | 500 页以上需引入 ANN |
| 实时性 | 新文档即刻可检索 | 需编译时间 |

---

## 5. 混合检索最佳实践

### 2026 生产级四层检索栈

```
┌─────────────────────────────────────────────┐
│  Stage 2: 重排序 (Reranking)                 │  Cross-encoder / ColBERT-V2
│  Top 50 → Top 10                            │
├─────────────────────────────────────────────┤
│  Stage 1: RRF 融合                           │  RRF (k=60)
│  四路检索结果合并                              │
├──────┬──────┬──────────┬───────────────────┤
│ BM25 │ Dense│ Learned  │ ColBERT-V2        │
│ 词法  │ 稠密 │ Sparse   │ 晚期交互          │
└──────┴──────┴──────────┴───────────────────┘
```

### 四个检索组件的分工

| 组件 | 强项 | 弱项 | 2026 代表 |
|------|------|------|----------|
| **BM25** | 精确匹配、产品代码、专有名词 | 语义理解 | Elasticsearch / OpenSearch |
| **Dense** | 释义、同义、概念匹配 | 稀有术语、精确字符串 | BGE-M3 / Voyage-3 / Cohere embed-v4 |
| **Learned Sparse** (SPLADE/BGE-M3-sparse) | 结合词法精确性+学习加权 | 比 BM25 计算成本高 | SPLADE / BGE-M3-sparse |
| **ColBERT-V2** | 细粒度 token 级匹配、长文档 | 存储成本 50-100× 单向量 | Jina-ColBERT-V2 |

### 逐层加成的经验数据

```
BM25 alone:           60% recall@10
Dense alone:          71% recall@10
BM25 + Dense (RRF):   78% recall@10
+ Sparse (RRF):       81% recall@10
+ ColBERT rerank:     86% recall@10
```

> 来源: callsphere.ai 2025-2026 基准测试，具体数据因语料库而异

### RRF 为什么是默认选择

**核心公式**：`score(d) = Σ 1/(k + rank_r(d))`，k 通常取 60

**为什么 RRF 击败线性组合**：
- BM25 产生无界正整数，cosine 相似度在 [-1, 1]——直接加权让 BM25 默认占优
- RRF 只操作排名位置，不需要归一化
- 2009 年 Cormack et al. SIGIR 论文证明 RRF 击败 Condorcet 和个体排名学习方法
- **无需调参**即可超越加权平均

**厂商融合算法差异（2024-2026）**：
- Weaviate v1.24：默认从 RRF 切换到 Relative Score Fusion
- Qdrant v1.10：原生支持 RRF
- Elasticsearch：需 Enterprise 授权——免费替代方案是 ranx Python 库

### 超越 RRF 的融合方法

| 方法 | 原理 | 优劣 |
|------|------|------|
| **RRF** | 排名位置的倒数求和 | 简单、无需调参、生产默认 |
| **CombSUM** | 归一化分数直接求和 | 对分数分布敏感 |
| **CombMNZ** | CombSUM × 出现次数 | 奖励出现在多个列表中的文档 |
| **Relative Score Fusion** (Weaviate) | 按分数相对位置加权 | 比线性组合好，但比 RRF 复杂 |
| **Learned Fusion** | 训练模型学习融合权重 | 理论最优但需训练数据、易过拟合 |

> "RRF is parameter-light and consistently beats learned fusion methods on standard benchmarks." — callsphere.ai, 2026

### 重排序：生产级 RAG 的非可选项

**2025-2026 重排序器选择**：

| 选项 | 类型 | 延迟 | 适用 |
|------|------|------|------|
| Cohere Rerank v3 | 托管 | ~50ms | 通用 |
| Voyage rerank-2.5 | 托管 | ~50ms | 指令跟随式重排序（2025.8 新增）|
| bge-reranker-v2 | 开源 | ~20ms | 自部署 |
| Jina Reranker v2 | 开源 | ~25ms | 多语言 |
| mxbai-rerank-large-v1 | 开源 | ~15ms | 竞争力强 |
| cross-encoder/msmarco-MiniLM | 开源 | ~8ms/CPU | 最快 |

**Voyage rerank-2.5 的新能力**：可在查询前添加自然语言指令引导相关性判断（如"优先含合规信息的结果"），报告比 Cohere Rerank v3.5 提升 7.94%。

**重排序对幻觉的影响**：减少 35% 幻觉（zylos.ai 基准）。

---

## 6. RAG 评估框架

### 两框架主导格局

| 维度 | RAGAS | ARES |
|------|-------|------|
| **核心思路** | 无参考评估——LLM 打分 | 置信度感知的 LLM 评判 |
| **四个核心指标** | Faithfulness / Answer Relevancy / Context Precision / Context Recall | Context Relevance / Answer Faithfulness / Answer Relevance |
| **是否需要标注** | 不需要（LLM 评判替代） | 需少量标注训练评判模型 |
| **评判模型** | 任意 LLM（GPT-4o-mini 常用） | 7B-13B Llama 变体 + 置信度头 |
| **校准** | 取决于评判 LLM | Cohen's kappa 校准 |
| **生产用法** | CI 中每次 PR 触发 | 每日生产流量采样漂移检测 |

### RAGAS 核心指标详解

| 指标 | 公式/定义 | 输入 | 关键洞察 |
|------|----------|------|---------|
| **Faithfulness** | 被上下文支持的声明数 / 总声明数 | Answer + Context | 检测幻觉——回答中的每个声明是否可溯源到检索上下文 |
| **Answer Relevancy** | cosine(embed(由答案生成的问题), embed(原始问题)) | Question + Answer | 往返检验——让 LLM 从答案反推问题，与原问题比较 |
| **Context Precision** | Top-K 中相关 chunk 数 / K | Question + Context | 检索质量——返回的 chunk 是否真的相关 |
| **Context Recall** | 上下文中找到的答案事实数 / 总事实数 | Ground Truth + Context | 需要参考答案——是否检索到了所有必要信息 |

> **关键陷阱**：Answer Relevancy 不衡量正确性——自信的错误答案可能得高分，必须与 Faithfulness 配合使用。

### 2026 评估工具全景

| 工具 | 定位 | GitHub Stars (Q1 2026) |
|------|------|----------------------|
| **RAGAS** | RAG 专用评估 | ~10k（最快增长） |
| **ARES** | 置信度校准评估 | — |
| **DeepEval** | 通用 LLM 评估 + RAG | — |
| **RAGBench** | 领域多样基准数据集 + TRACe 框架 | — |
| **VERA** | 跨编码器聚合 + Bootstrap 置信区间 | — |
| **BenchmarkQED** | 微软开源 RAG 自动化基准 | — |
| **Promptfoo** | Prompt 测试 + 红队 | — |

### 生产级评估流水线最佳实践

```
CI (每次 PR):
  RAGAS on 200-500 golden set
  Faithfulness < 0.85 → 阻断合并
  Context Precision < 0.80 → 阻断合并

生产 (每日):
  ARES on 10% 生产流量采样
  Faithfulness 下降 → PagerDuty 告警

关键规则:
  ✅ 先建 golden set——没有 ground truth 评估毫无意义
  ✅ 锁定评判模型 + 版本——评判模型漂移 ≠ 代码回归
  ❌ 永远不要让同族模型评判自己
```

### RAG 成熟度模型（Bilytica 50+ 部署经验）

| 级别 | 描述 | 精度 | 企业就绪度 |
|------|------|------|----------|
| Basic | 朴素 chunk + 检索 + 生成 | 60-70% | 仅 PoC |
| Intermediate | 混合搜索 + 重排序 | 75-82% | 部门级 |
| Advanced | 多索引 + 查询路由 + 引用 | 85-91% | 企业级 |
| Expert | Agentic RAG + 知识图谱 + 反馈闭环 | 92-97% | 关键任务 |

---

## 7. 多模态 RAG

### ColPali 革命：跳过解析，直接看图

**核心洞察**：不再 OCR → 文本提取 → 分块 → 嵌入，而是把 PDF 页面当图像，让视觉语言模型直接理解。

**ColPali 工作流**：
1. 每个 PDF 页面渲染为高分辨率图像
2. 视觉编码器（SigLIP）生成 ~1030 个 patch embedding
3. 语言模型（Gemma-2B）处理 patch 特征
4. 投影层映射到低维空间（D=128）
5. Late Interaction 机制：查询 token 与 patch 做细粒度 MaxSim 匹配

**2026 模型家族**：

| 模型 | 骨干 | 特点 |
|------|------|------|
| ColPali | PaliGemma-3B | 原始版本 |
| ColQwen2 | Qwen2-VL | 多语言更强 |
| ColQwen2.5 | Qwen2.5-VL | ViDoRe V2 排行榜前列 |
| ColSmol (256M/500M) | 轻量 | 成本敏感部署 |

**基准变化**：ViDoRe V1 已饱和（多模型超 90 nDCG@5）；ViDoRe V2（2025.5）更难、更多样、多语言，ColPali 在视觉推理任务仍领先，但单向量模型（Cohere Embed 4、voyage-multimodal-3.x）在多数企业语料上已具竞争力。

### 何时选择 ColPali vs 传统文本管道

| 场景 | 推荐方案 |
|------|---------|
| 图表密集语料（论文/工程手册/金融报告） | ColPali |
| 高风险查询（法律/医疗/合规） | ColPali |
| 解析管道本身是运维痛点 | ColPali |
| 纯文本语料 + BM25 混合需求 | 传统文本 + BM25 |
| <50ms 延迟要求 | 单向量 |
| 成本敏感 + 非视觉内容 | 单向量 |

### 2026 PDF 解析器选择

| 解析器 | 类型 | 强项 |
|--------|------|------|
| Unstructured.io | 开源核心 | 返回类型化元素（Title/Table/Image） |
| LlamaParse | LlamaIndex 托管 | 复杂布局、返回 Markdown |
| Docling | IBM 开源 | 科学论文、结构化文档 |
| Marker | 开源 | PDF→Markdown，Surya OCR，快速 |
| MinerU | OpenDataLab 开源 | 2025 年表格/图片提取基准上升 |
| Microsoft Table Transformer | 开源 | 无边框/复杂表格 |

### 表格和结构化数据处理最佳实践

1. **表格**：使用 Microsoft Table Transformer 提取 → 转为 Markdown 或 JSON → 独立嵌入
2. **图片**：ColPali 视觉嵌入 or 描述生成 → 文本嵌入
3. **公式**：LaTeX 提取 → 保留原文格式
4. **混合页面**：ColPali 全页视觉嵌入最稳，避免分区域提取的复杂性

---

## 8. 生产级 RAG 模式

### 成功部署的七种模式

| # | 模式 | 效果 | 实现要点 |
|---|------|------|---------|
| 1 | **混合搜索** (向量+关键词) | 比单一方法提升 15-23% | BM25 + Dense → RRF 融合 |
| 2 | **上下文感知分块** | 避免表格/段落被切碎 | 结构感知分块（Markdown/HTML header）→ 递归分块 |
| 3 | **多查询检索** | 弥补词汇差异 | 生成 3-5 个查询变体 → 合并结果 |
| 4 | **重排序管道** | 精度提升 18-25% | 先召回 top-100，cross-encoder 精排 top-10 |
| 5 | **引用锚定** | 捕获幻觉 | 每个声明必须引用源 chunk + 页码/段落 |
| 6 | **查询路由** | 不同问题走不同管道 | 分类器 → 法规索引/工程文档/SQL |
| 7 | **反馈闭环** | 持续改进 | 点赞/点踩 → 引用点击率 → 人工纠正 → 回流到检索调优 |

### 五种反模式

| 反模式 | 后果 |
|--------|------|
| 对所有文档一视同仁 | 2 页政策备忘录和 200 页技术手册需要不同分块策略 |
| 忽略元数据 | 文档日期/作者/部门是强大的检索信号 |
| 单向量存储架构 | 一个索引无法服务所有查询类型 |
| 无评估框架 | 无法衡量就无法改进 |
| 跳过人在回路 | 高风险领域需要人工审核边缘情况 |

### 生产架构关键层

```
┌──────────────────────────────────────────────────┐
│  API Gateway (限流 + 认证)                         │
├──────────────────────────────────────────────────┤
│  Query Service (异步 FastAPI)                      │
│  ├── Semantic Cache (Redis, 30-50% 命中率)         │
│  ├── Embedding Cache (60-80% 成本节省)             │
│  ├── Query Router (简单→Haiku, 复杂→Sonnet)       │
│  └── Result Cache                                  │
├──────────────────────────────────────────────────┤
│  Retrieval Layer                                   │
│  ├── Vector DB (Qdrant/Pinecone, 多分片)           │
│  ├── BM25 (Elasticsearch/OpenSearch)              │
│  ├── RRF Fusion                                    │
│  └── Cross-encoder Reranker (top-50 → top-10)     │
├──────────────────────────────────────────────────┤
│  Generation Layer                                  │
│  ├── Model Router (60-80% 成本削减)                │
│  ├── Streaming Response                            │
│  └── Citation Extraction                           │
├──────────────────────────────────────────────────┤
│  Observability                                     │
│  ├── LangSmith / Langfuse / Arize Phoenix         │
│  ├── RAGAS Metrics (per-PR CI)                     │
│  └── ARES Drift Detection (daily prod)             │
└──────────────────────────────────────────────────┘
```

### 延迟优化清单

| 技术 | 效果 |
|------|------|
| 语义缓存 | 减少 30-50% LLM 调用 |
| 流式响应 | 用户感知速度提升 3× |
| 并行检索 | 检索和查询预处理并发，省 100-200ms |
| 批量嵌入 | 减少嵌入 API 往返 |
| 智能模型路由 | 60-80% 成本削减 |
| Matryoshka 降维 | 83% 存储节省（512 vs 3072 维） |
| 预计算常用查询嵌入 | 检索步从 ~120ms → <5ms |

### 典型延迟分解

```
总延迟 2-7 秒:
  查询处理:      50-200ms
  向量搜索:      100-500ms
  文档检索:      200-1000ms
  重排序:        300-800ms
  LLM 生成:      1000-5000ms   ← 瓶颈
```

### 分块最佳实践

| 参数 | 推荐值 | 依据 |
|------|-------|------|
| 块大小 | 256-512 tokens | 平衡上下文完整性与检索精度 |
| 重叠 | 10-20% (50-100 tokens) | 防止关键信息跨越边界 |
| 方法 | 结构感知 > 递归 > 固定 | Markdown/HTML header 分块效果最好 |
| 语义分块 | 精度提升 70% 但计算成本更高 | 适合高价值场景 |

### 实施路线图

```
Week 1-2:  基础
  ├── 文档摄入管道
  ├── 嵌入模型 + 向量库选型
  ├── 基础向量搜索
  └── 评估数据集 (50+ QA 对)

Week 3-4:  质量
  ├── 混合搜索 (向量 + BM25)
  ├── 重排序
  ├── 分块策略优化
  └── 来源引用

Week 5-6:  生产化
  ├── 访问控制过滤
  ├── 缓存 + 流式
  ├── 可观测性
  └── 增量索引管道

Week 7-8:  优化
  ├── 系统评估 + 参数调优
  ├── A/B 测试不同配置
  └── 多查询检索（复杂问题）
```

---

## 附录：2026 构建 RAG 系统的快速决策树

```
开始 RAG 项目？
├── 分块: 递归 (256-512 tokens, 10-20% overlap)
├── 检索: 混合 (BM25 + Dense)
├── 融合: RRF (k=60)
├── 重排序: Cross-encoder (50-75 候选)
└── 评估: RAGAS 框架

需要更高精度？
├── 语义分块
├── GraphRAG / KAG
├── + SPLADE / ColBERT-V2 稀疏检索
└── Agentic RAG 模式

延迟问题？
├── 批处理
├── 语义缓存
├── 流式响应
└── 智能模型路由

成本问题？
├── 模型路由 (简单→Haiku, 复杂→Sonnet)
├── Matryoshka 降维
└── 嵌入缓存

幻觉问题？
├── 重排序
├── Self-RAG / CRAG
├── 引用锚定
└── 知识编译 (LLM Wiki)
```

---

## 参考来源

- bestaiweb.ai: "Agentic RAG Architecture" / "LangGraph, LlamaIndex Workflows, and Vectara: 2026 Landscape"
- andrew.ooo: "Best Agentic RAG Frameworks (April 2026)"
- subagentic.ai: "How to Choose Agentic RAG Patterns for Production in 2026"
- Microsoft Research: Project GraphRAG / LazyGraphRAG / DRIFT / Claimify / VeriTrail / BenchmarkQED
- HKUDS/LightRAG GitHub: v1.4.15 changelog
- OpenSPG/KAG: 官方文档 + 掘金深度解析
- Karpathy: "LLM Wiki" GitHub Gist (2026.4)
- sage-wiki / llm-wiki / WikiLLM: 开源实现
- digitalapplied.com: "Hybrid Search: BM25, Vector & Reranking Reference 2026"
- callsphere.ai: "Hybrid Search 2026: BM25 + Dense + ColBERT-V2 + Learned Sparse"
- turion.ai: "Hybrid Search in Production: BM25 + Dense Retrieval"
- callsphere.ai: "RAG Evaluation in 2026: RAGAS vs ARES"
- inference.net: "LLM Evaluation Tools: Complete Comparison Guide (2026)"
- bigdataboutique.com: "Multimodal RAG in 2026"
- freeacademy.ai: "Multi-Vector Retrieval & ColPali Vision RAG (2026)"
- callsphere.ai: "Late Interaction Models: ColPali, Jina-ColBERT-V2"
- inithouse.com: "RAG in Production: Complete Guide 2026"
- markaicode.com: "Enterprise RAG Architecture"
- bilytica.com: "Enterprise RAG in Production: Lessons from 50 Deployments"
- zylos.ai: "RAG Architectures 2025: Deep Dive"
