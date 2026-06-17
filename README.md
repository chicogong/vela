# Vela — The Compilable Retrieval Engine

> Sail constellation — 帆推动航行，Vela 推动知识检索

Vela 是一个**可编译的 AI 原生检索引擎**：知识进去，编译产物出来，编译后知识上高速查询。核心做两件事：**知识编译**和**实体图谱**——检索交给 ES/Infinity/Qdrant，Vela 专注"让知识可编译、可推理、可积累"。

---

## 一、为什么需要 Vela

### 现有方案的痛点

| 痛点 | 现状 | Vela 的解法 |
|------|------|------------|
| **每次查询从零检索** | 传统 RAG 没有知识积累，同一问题问 100 次就推理 100 次 | 3-Pass 知识编译：编译一次，持续使用，查询低成本 |
| **Agent 无法做关系推理** | 传统引擎只返回相似文档片段，"X 和 Y 什么关系"回答不了 | 内置实体图谱，N 跳关系遍历，引擎级延迟 |
| **多源知识冲突** | 查询时拼接多数据源，矛盾信息无法处理 | 编译时整合，三类冲突策略自动处理 |
| **检索能力无法被 Agent 发现** | Agent 需要读文档写集成代码才能调检索 | MCP Server + Skill 定义，Agent 自描述发现和调用 |

### 市场验证

| 数据 | 说明 |
|------|------|
| RAG 市场 2025~2026 | $2-8B，CAGR 40-60%，爆发期 |
| RAGFlow 82K stars | 证明"解决真痛点"有巨大市场 |
| LightRAG 29K stars | 证明 GraphRAG 有真实需求 |
| Infinity 4.5K stars | 唯一定位重叠的竞品，但**不做知识编译和推理** |

**关键洞察**：检索是已解决的 commodity（ES/Qdrant/Infinity 都能做）。**知识编译是蓝海**——没有人把"编译一次持续用"做成引擎级能力。

### 调研支撑

| 调研来源 | 核心发现 |
|---------|---------|
| [6 引擎架构对比](docs/research/search-engine-architecture-research.md) | 没有一家做知识编译，检索能力已 commodity |
| [RAG 趋势 2025-26](docs/research/RAG_Trends_2025_2026.md) | Agentic RAG 是趋势、知识编译是范式转移 |
| [竞品深度分析](docs/competitive-analysis.md) | 6 大竞品 5 个共同 Gap，知识编译是唯一蓝海 |
| [场景与使用指南](docs/scenarios-and-usage.md) | 知识编译 + 实体图解决 80% 的 RAG 痛点 |
| [测试与验证计划](docs/testing-plan.md) | 3 层测试 + BEIR 基准 + 编译质量评估 |

---

## 二、核心能力

### 1. 知识编译 — 编译一次，持续使用

传统 RAG 每次查询从零检索碎片，没有知识积累。Vela 引入 **3-Pass 知识编译**：

```
Raw Documents
  │
  ├─→ Pass 1: Ingest   → 归一化 + 分块 + 去重
  │
  ├─→ Pass 2: Enrich   → 实体/关系提取 + 冲突处理（可选，按需开启）
  │
  └─→ Pass 3: Index    → 编译产物写入检索后端
        │
        └─→ Compiled Knowledge（可查询、可积累、可增量更新）
```

| 维度 | 传统 RAG | Vela 知识编译 |
|------|---------|-------------|
| 知识积累 | 无 — 每次从零开始 | 有 — 持续编译、增量更新 |
| Token 成本 | 每次查询重新推理 | 编译一次，查询低成本 |
| 查询质量 | 依赖 chunk 检索质量 | 直接查询已组织知识 |
| 多源冲突 | 查询时拼接，无法处理 | 编译时整合，三类冲突策略 |
| 增量更新 | 重新索引全部文档 | 只编译新增/变更文档 |

**为什么不 5-Pass**：原始设计的 5-Pass（Ingest→Extract→Resolve→Compile→Index）过于沉重——Extract+Resolve+Compile 全程需要 LLM 调用，500 页文档编译成本 $50-200，用户期望秒级可检索。3-Pass 把 Enrich 做成**可选模块**，默认走纯检索路径，按需开启知识增强。

### 2. 实体图谱 — Agent 需要关系推理

传统引擎只返回相似文档，Agent 无法回答"X 和 Y 什么关系"。

```
Entity: "Transformer" ─── invented_by ──→ Entity: "Google Brain"
       │                                      │
       └─── is_type_of ──→ Entity: "Neural Architecture"
                                          │
                               2-hop ────→ Entity: "Attention Mechanism"
```

**引擎级实体图 vs 框架层实体图**：

| 维度 | Vela（Go 引擎级） | LightRAG/KAG（Python 框架层） |
|------|------------------|-------------------------------|
| N-hop 遍历延迟 | < 10ms | 100ms+ |
| 存储 | 内存 + SQLite 持久化 | NetworkX / 内存 |
| 可嵌入性 | 单 binary，零外部依赖 | 依赖 Python 运行时 |
| 最大跳数 | 默认 2，硬上限 5 | 无硬限制但性能差 |

### 3. CLI 原生支持 — 零配置，5 分钟体验

Vela 提供完整的 CLI 工具，支持本地模式（零配置）和远程模式（连接服务器）：

```bash
# 安装
make build

# 本地模式：零配置，进程内直接调用（默认）
vela store --collection docs --file data.jsonl
vela find "machine learning" --collection docs
vela compile --collection docs
vela entity get entity-ml

# 远程模式：连接 Vela 服务器
vela find "query" --server http://localhost:8080 --collection docs

# 启动服务器
vela serve
```

| 命令 | 说明 |
|------|------|
| `vela serve` | 启动 Vela 服务器（REST + MCP） |
| `vela store --collection NAME` | 写入文档（支持 JSON Lines / stdin pipe，自动 embedding） |
| `vela find QUERY --collection NAME` | 检索编译产物（hybrid/bm25/knn + reranker） |
| `vela compile --collection NAME` | 触发知识编译（含 LLM 实体提取） |
| `vela entity get\|query\|neighbors` | 实体图操作 |
| `vela eval --dataset scidocs` | 评测检索质量（NDCG/Recall/MRR） |
| `vela version` | 版本信息 |

**全局 Flags**：`--server URL`（远程模式）、`--output json|table`（输出格式）、`--config FILE`（配置文件）、`--verbose`

**Hybrid 架构**（docker 风格）：
- 默认 = LocalClient（in-process，零配置，5 分钟体验）
- `--server URL` = HTTPClient（远程模式，生产环境）
- CLI 和 MCP Server 共用 Client 接口，杜绝逻辑分叉

**检索能力层次**：
- **L1 真实检索**：ES BM25 + kNN 向量检索 + RRF 融合 + 3 种 Reranker（CrossEncoder / TEI / Jina）
- **L2 实体图谱**：LLM 实体/关系提取 → 引擎级 N-hop 图遍历
- **L3 编译评测**：`vela eval --compare` 量化编译前后质量提升

### 4. Agent 原生接入 — MCP + Skill + Tool Calling

Vela 的能力通过三种方式暴露给 AI Agent：

| 接入方式 | 适用场景 | 说明 |
|---------|---------|------|
| **MCP Server** | AI Agent 自主发现 | `vela-store` + `vela-find` + `vela-compile` + `vela-compile-status` 四个 tool |
| **Skill 定义** | Agent 平台集成 | 声明式 skill 描述，Agent 按需调用 |
| **gRPC / REST** | 应用集成 | 传统 API，支持任何语言 |

**MCP 四工具模式**：

```json
// vela-store: 写入文档
{ "name": "vela-store", "description": "Store documents into Vela for compilation and retrieval" }

// vela-find: 查询编译产物
{ "name": "vela-find", "description": "Find compiled knowledge by query" }

// vela-compile: 触发知识编译
{ "name": "vela-compile", "description": "Compile documents into structured knowledge with entity extraction" }

// vela-compile-status: 查询编译状态
{ "name": "vela-compile-status", "description": "Check the status of a compilation job" }
```

**Skill 定义**：

```yaml
name: vela-knowledge-query
description: Query compiled knowledge and entity relationships
tools:
  - vela-store
  - vela-find
  - vela-compile
parameters:
  collection:
    type: string
    description: Target knowledge collection
  compile_options:
    enable_enrich: true
    conflict_strategy: merge
```

---

## 三、架构

```
┌─────────────────────────────────────────────────┐
│  L3  Knowledge Compiler                         │
│  3-Pass Pipeline · Conflict Resolution           │
│  Ingest → Enrich(optional) → Index               │
├─────────────────────────────────────────────────┤
│  L2  Entity Graph                               │
│  In-memory + SQLite · N-hop BFS (default 2, max 5) │
│  Entity/Relation CRUD · Type/Confidence filter   │
├─────────────────────────────────────────────────┤
│  L1  Retrieval Adapter                          │
│  Strategy + RRF · Reranker interface             │
│  (委托检索给 ES / Infinity / Qdrant / Memory)    │
└────────────────┬────────────────────────────────┘
                 │
    ┌────────────┼────────────┐
    │            │            │
┌───▼───┐  ┌────▼────┐  ┌───▼───┐
│  ES   │  │Infinity │  │Memory │
│8.14+  │  │         │  │(test) │
└───────┘  └─────────┘  └───────┘
```

| 层 | 核心能力 | 差异化程度 | 说明 |
|----|---------|----------|------|
| **L3 知识编译** | 3-Pass Pipeline | **5x** — 唯一无竞品 | 核心差异化，定义新品类 |
| **L2 实体图谱** | N-hop 遍历 | **3x** — 引擎级延迟 | Go vs Python 量级优势 |
| **L1 检索适配** | RRF + Adapter | **1.5x** — commodity | 必备但不差异化，委托给专业引擎 |

**设计原则**：
- **不重建轮子**：检索让 ES/Infinity/Qdrant 做，Vela 做它们做不了的（编译 + 图）
- **5 分钟可体验**：默认走纯检索路径，Enrich 按需开启，零 LLM 成本启动
- **增量友好**：只编译新增/变更文档，不强制全量重编译

### 核心接口

```go
// L3: 编译步骤可插拔
type Pass interface {
    Name() string
    Execute(ctx, PassInput) → PassOutput
}

// L2: 实体图操作
type EntityGraph interface {
    AddEntity(ctx, Entity) → error
    AddRelation(ctx, EntityRelation) → error
    Neighbors(ctx, entityID, depth, filters) → []Entity
    QueryEntities(ctx, filters) → []Entity
}

// L1: 检索后端适配
type Adapter interface {
    Search(ctx, SearchRequest) → SearchResponse
    Ingest(ctx, IngestRequest) → IngestResponse
    Delete(ctx, DeleteRequest) → DeleteResponse
    Close() → error
}
```

---

## 四、ANRP 协议

Vela 通过 **ANRP** (AI-Native Retrieval Protocol) 定义标准接口。4 个服务，8 个 RPC 方法：

```
┌──────────────────────────────────────────────────┐
│                  ANRP Protocol                    │
├──────────────┬──────────────┬──────────┬──────────┤
│ SearchService│ IngestService│EntitySvc │CompileSvc│
│ Search()     │ Ingest()     │Query()   │GetStatus()│
│ Suggest()    │ Delete()     │Get()     │Trigger() │
└──────────────┴──────────────┴──────────┴──────────┘
```

**API 策略**：REST-first（人类开发者） + MCP（AI Agent） + gRPC（高性能场景）

| API | 优先级 | 用途 |
|-----|--------|------|
| **REST** | 一等公民 | 开发者主入口，curl 即可调试 |
| **MCP** | 一等公民 | AI Agent 自主发现和调用 |
| **gRPC** | 辅助 | 微服务间调用、批量操作 |

---

## 五、与同类项目对比

| 维度 | **Vela** | Infinity | LightRAG | KAG | ES 8.x | RAGFlow |
|------|---------|----------|----------|-----|--------|---------|
| **定位** | 可编译检索引擎 | AI原生数据库 | GraphRAG | 知识增强生成 | 搜索引擎 | 全栈RAG |
| **知识编译** | 3-Pass Pipeline | ❌ | ❌ | ⚠️ (逻辑推理) | ❌ | ❌ |
| **实体图** | 引擎级 N-hop | ❌ | ✅ (Python) | ✅ (Python) | ❌ | ⚠️ (keyword) |
| **CLI** | ✅ Hybrid（8 子命令，local+remote） | ❌ (无用户CLI) | ❌ (第三方remote-only) | ❌ (无CLI) | ✅ (运维类) | ❌ (Web-only) |
| **MCP/Skill** | 一等公民（4 tools） | ❌ | ❌ | ❌ | ❌ | ❌ |
| **检索** | 委托 Adapter + 3 种 Reranker | ✅ 自建 | ❌ 委托 | ❌ 委托 | ✅ 自建 | ❌ 委托 |
| **语言** | Go | C++20 | Python | Python | Java | Go+Python |
| **延迟(N-hop)** | <10ms | N/A | 100ms+ | 100ms+ | N/A | N/A |
| **Stars** | 新项目 | 4.5K | 29K | 8K | 行业标准 | 82K |

**Vela 的定位**：不是又一个向量数据库，不是又一个 RAG 框架，而是**检索的 LLVM**——知识进，编译产物出，编译后知识上高速查询。检索引擎是 L1 适配器，RAG 框架是上层消费者。

---

## 六、Roadmap

### Phase 0 — 核心编译 + 图（4 周）

**目标**：3-Pass 编译 + 实体图可用，MCP Server 可用

| 里程碑 | 产出 |
|--------|------|
| M0.1 协议定义 | 5 个 proto 文件 + MCP tool 定义 + Skill schema |
| M0.2 知识编译 | 3-Pass Pipeline (Ingest + Enrich + Index) |
| M0.3 实体图谱 | 内存图 + SQLite 持久化 + EntityService |
| M0.4 检索适配 | Memory Adapter + ES 8.14+ Adapter |
| M0.5 服务化 | REST + MCP Server + gRPC + Docker 一键启动 |

**Phase 0 不做**：增量编译（Phase 1）、Infinity Adapter（Phase 1）、Agent Gateway（Phase 3）

### Phase 1 — 增量编译 + 多后端（6 周）

| 里程碑 | 产出 |
|--------|------|
| M1.1 增量编译 | 只编译变更文档，不全量重编译 |
| M1.2 Infinity Adapter | 对接 Infinity 做检索后端 |
| M1.3 Skill 生态 | 开放 Skill 定义，支持第三方 skill |
| M1.4 编译质量评估 | 编译产物 vs 原始文档的 NDCG 对比 |

### Phase 2 — 深度编译（8 周）

| 里程碑 | 产出 |
|--------|------|
| M2.1 冲突处理 | merge/keep_both/flag 三类策略生产级 |
| M2.2 概念阈值 | ≥N 个来源才创建独立概念页 |
| M2.3 Reranker 增强 | LLM 打分重排（编译产物上的精排） |
| M2.4 图谱增强 | 图谱辅助编译决策（高置信度关系优先编译） |

### Phase 3 — Agent 生态（持续）

- Intent Router（L4 Agent Gateway）
- A2A 协议桥接
- GraphRAG 集成（LightRAG / KAG）
- 更多 Adapter（Qdrant / PostgreSQL+pgvector）
- 托管服务

---

## 七、项目结构

```
vela/
├── protocol/
│   ├── buf.yaml                       # Buf lint + breaking change 配置
│   ├── buf.gen.yaml                   # 代码生成配置
│   └── anrp/v1/                       # ANRP v0.1 协议定义
│       ├── common.proto               # 公共类型
│       ├── search.proto              # SearchService
│       ├── ingest.proto              # IngestService
│       ├── entity.proto              # EntityService
│       └── compile.proto             # CompileService
│
├── mcp/                               # MCP 工具定义
│   └── schema.json                    # MCP tool schema (JSON Schema)
│
├── skill/                             # Skill 定义
│   ├── vela-knowledge-query.yaml      # 核心检索 skill
│   └── vela-compile.yaml              # 编译 skill
│
├── implementations/
│   └── go/                            # Go 参考实现
│       ├── cmd/vela/                  # CLI 命令
│       │   ├── main.go               # root command + cobra/viper 初始化
│       │   ├── serve.go              # vela serve
│       │   ├── store.go              # vela store
│       │   ├── find.go               # vela find
│       │   ├── compile.go            # vela compile
│       │   ├── entity.go             # vela entity (get/query/neighbors)
│       │   └── version.go            # vela version
│       ├── internal/
│       │   ├── client/               # Client 接口层
│       │   │   ├── client.go         # Client interface 定义
│       │   │   ├── local.go          # LocalClient（in-process）
│       │   │   ├── http.go           # HTTPClient（remote）
│       │   │   └── output.go         # 输出格式化（table/json）
│       │   ├── api/                  # REST API handler
│       │   │   └── handler.go        # 7 endpoints，委托 Client 接口
│       │   ├── compile/              # L3 知识编译
│       │   │   ├── compiler.go        # 3-Pass Pipeline + Pass interface
│       │   │   ├── ingest_pass.go     # Pass 1: 归一化+分块
│       │   │   ├── enrich_pass.go     # Pass 2: 实体提取(可选)
│       │   │   └── index_pass.go      # Pass 3: 写入检索后端
│       │   ├── entity/               # L2 实体图谱
│       │   │   ├── graph.go          # 内存有向图 + N-hop BFS
│       │   │   └── sqlite.go         # SQLite 持久化
│       │   ├── search/               # L1 检索适配
│       │   │   ├── engine.go         # RRF 融合 + Reranker + Strategy
│       │   │   └── reranker.go       # CrossEncoder / TEI / Jina Reranker
│       │   ├── adapter/              # L1 存储适配器
│       │   │   ├── adapter.go
│       │   │   ├── memory/
│       │   │   └── elasticsearch/
│       │   ├── embedding/            # 向量化服务
│       │   │   └── embedding.go      # HashEmbedder + OpenAI Embedder
│       │   ├── llm/                  # LLM 服务
│       │   │   └── llm.go            # OpenAI Chat + CompileLLMClient
│       │   ├── eval/                 # 评测框架
│       │   │   ├── eval.go           # NDCG/Recall/MRR 计算引擎
│       │   │   └── beir.go           # BEIR 数据集加载器
│       │   ├── grpcsvc/              # gRPC 服务实现（委托 Client 接口）
│       │   ├── e2e/                  # 端到端集成测试
│       │   └── config/
│       ├── api/v1/                    # protobuf 生成代码（ANRP v1 gRPC）
│       ├── mcp/                       # MCP Server 实现
│       │   ├── server.go             # MCP stdio + SSE/HTTP transport
│       │   ├── tools.go             # ToolNames（4 tools）
│       │   └── server_test.go
│       └── go.mod
│
├── docs/
│   ├── architecture.md              # 架构设计详解
│   ├── protocol-spec.md             # ANRP 协议规格
│   ├── cli-design-spec.md           # CLI 设计规格
│   ├── competitive-analysis.md      # 竞品深度分析
│   ├── scenarios-and-usage.md       # 场景与使用指南
│   ├── testing-plan.md              # 测试与验证计划
│   └── research/                    # 调研报告
│
├── docker/
│   └── docker-compose.yml
│
├── .gitignore
├── Dockerfile
├── LICENSE                           # MIT
├── Makefile
└── README.md                         # 本文件
```

---

## 八、命名由来

[Vela](https://en.wikipedia.org/wiki/Vela_(constellation)) — 船帆座，南天星座。

- **帆**：最简单的动力装置，捕捉风推动航行 — **Vela 让知识检索更简单**
- **编译**：帆把风转化为动力 — **Vela 把原始文档编译为可用知识**
- **Vela Pulsar**：已知最快脉冲星（89ms 周期）— **编译后查询要快**

---

## License

MIT
