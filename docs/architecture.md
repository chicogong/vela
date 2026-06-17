# Vela 架构设计

## 设计哲学

**核心定位**：Vela = "Retrieval's LLVM" — 可编译的检索引擎。

| 原则 | 说明 | 依据 |
|------|------|------|
| **编译是核心** | 知识编译是唯一 5x 差异化，检索是 commodity | 6 大竞品无一家做编译，ES/Qdrant/Infinity 都能检索 |
| **不重建轮子** | 检索委托给 ES/Infinity/Qdrant，Vela 做它们做不了的 | ZincSearch "轻量 ES" 陷阱证明——做 X 的轻量版，天花板是 X 的部分用户 |
| **5 分钟可体验** | 默认纯检索路径，Enrich 按需开启，零 LLM 成本启动 | Meilisearch 49K stars 证明——第一体验必须是魔法时刻 |
| **增量友好** | 只编译变更文档，不强制全量重编译 | GraphRAG 最大痛点是全量重建，LightRAG 核心卖点是增量 |
| **Agent 原生** | MCP + Skill + Tool Calling 一等公民 | 2026 年 Agent 自主发现工具是趋势，Qdrant/Milvus 已有 MCP |

## 三层架构

```
┌─────────────────────────────────────────────────┐
│  L3  Knowledge Compiler                         │
│  3-Pass Pipeline · Conflict Resolution           │
│  Ingest → Enrich(optional) → Index               │
│  ┌─────────────────────────────────────────────┐ │
│  │ Enrich Pass (optional)                       │ │
│  │ ├─ Entity Extraction (NER/LLM)              │ │
│  │ ├─ Relation Extraction                      │ │
│  │ ├─ Entity Disambiguation                    │ │
│  │ └─ Conflict Resolution (merge/keep/flag)    │ │
│  └─────────────────────────────────────────────┘ │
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

### 为什么三层不是五层

原始设计是五层（L1 存储→L2 检索→L3 语义→L4 编译→L5 网关），但市场验证表明：

| 层 | 原始设计 | 问题 | 新设计 |
|----|---------|------|--------|
| L1 存储 | Adapter | ✅ 正确 | 保留，委托给专业引擎 |
| L2 检索 | Strategy + RRF + Reranker | **commodity**，不差异化 | 保留实现但降级为适配层 |
| L3 语义 | Entity Graph | ✅ 3x 差异化 | 保留，提升为 L2 |
| L4 编译 | 5-Pass Pipeline | **过于沉重**，5-Pass→3-Pass | 保留，提升为 L3，简化为 3-Pass |
| L5 网关 | Intent Router | Phase 3，暂不需要 | 移到 Phase 3 |

---

## L1 — Retrieval Adapter

**职责**：委托检索给专业引擎，Vela 不自建检索

**为什么不做自建检索**：
- ES 的 BM25 是工业标准，Infinity 的混合检索性能最优——自建不会更好
- ZincSearch 陷阱：做"轻量 ES"的天花板是 ES 的部分用户
- Vela 的价值在上层（编译+图），不在检索层

### Adapter 接口

```go
type Adapter interface {
    Search(ctx, SearchRequest) → SearchResponse
    Ingest(ctx, IngestRequest) → IngestResponse
    Delete(ctx, DeleteRequest) → DeleteResponse
    Close() → error
}
```

### Strategy 模式

```go
type Strategy interface {
    Name() string
    Execute(ctx, Adapter, SearchRequest) → []ScoredDoc
}
```

内置 Strategy：BM25Strategy、KNNStrategy。可扩展但不作为核心差异化——这是工程基础，不是卖点。

### RRF 融合

```
RRF(d) = Σ 1/(k + rank_i(d))    k=60 (default)
```

**为什么 RRF 是默认**：
- BM25 产生无界正整数，cosine 在 [-1, 1]——直接加权让 BM25 默认占优
- RRF 只操作排名位置，不需要归一化
- ES/Qdrant/Weaviate/Infinity 均支持 RRF
- 经验数据：BM25 60% → +Dense 78% → +Reranker 86% recall@10

**补充能力**（Phase 1+）：
- Weighted RRF：可按 retriever 调权重
- Convex Combination (alpha)：精确控制语义/关键词权重

### Reranker 接口

```go
type Reranker interface {
    Name() string
    Rerank(ctx, query, docs) → []ScoredDoc
}
```

内置 NoopReranker + CrossEncoderReranker + TEIReranker + JinaReranker。这是**工程便利**，不是核心差异化——Cohere Rerank 3 行代码就能做到。

| Reranker | 适用场景 | 说明 |
|----------|---------|------|
| NoopReranker | 默认/测试 | 不重排，直接返回 |
| CrossEncoderReranker | 自部署 | 通用 cross-encoder API，兼容 bge-reranker 等模型 |
| TEIReranker | 本地 GPU | HuggingFace TEI 端点，推荐 bge-reranker-v2-m3 |
| JinaReranker | 云端 API | Jina Rerank API，零部署成本 |

配置方式（`vela.yaml`）：

```yaml
search:
  reranker_type: tei          # none / cross_encoder / tei / jina
  reranker_endpoint: http://localhost:8188/rerank
  reranker_api_key: ""        # Jina 或 cross_encoder 的 API Key
  reranker_model: ""          # cross_encoder 的模型名
```

### Adapter 选型

| 后端 | 强项 | 弱项 | 适合场景 |
|------|------|------|---------|
| Elasticsearch 8.14+ | Retriever API 灵活、BM25 最强 | 向量索引不如专用库 | 全文+向量混合 |
| Infinity | 4 路混合检索（Dense+FT+Sparse+Tensor） | 集群不成熟 | 高性能混合检索 |
| Memory | 零依赖 | 无持久化 | 开发测试 |

---

## L2 — Entity Graph

**职责**：实体提取、关系构建、N 跳遍历

**协议接口**：`SemanticInterface`（EntityService）

### 数据模型

- `Entity` — 实体（人/概念/事件/地点/组织），含置信度 + 来源数
- `EntityRelation` — 有向关系，含关系类型 + 置信度 + 来源文档

### 为什么引擎级实体图有 3x 优势

| 维度 | Vela（Go 引擎级） | LightRAG/KAG（Python 框架层） |
|------|------------------|-------------------------------|
| N-hop 延迟 | < 10ms | 100ms+ |
| 存储 | 内存 + SQLite 持久化 | NetworkX / 内存 |
| 可嵌入性 | 单 binary，零依赖 | 依赖 Python 运行时 |
| 并发安全 | Go 原生支持 | GIL 限制 |

### 设计约束

- **最大跳数**：默认 2，硬上限 5——每多一跳结果集可能指数膨胀
- **持久化**：内存图 + SQLite，重启后自动加载
- **结果集上限**：N-hop 查询必须设 limit，防止超时
- **关系类型过滤**：支持按关系类型过滤遍历

### 持久化策略

```
写入路径: Entity/Relation → 内存图(同步) → SQLite(WAL, 异步刷盘)
读取路径: 内存图优先 → 未命中查 SQLite
启动路径: SQLite → 全量加载到内存图
```

---

## L3 — Knowledge Compiler

**职责**：3-Pass 知识编译，编译一次持续使用

**协议接口**：`CompileInterface`（CompileService）

### 3-Pass 编译流程

| Pass | 名称 | 输入 | 输出 | LLM? |
|------|------|------|------|------|
| 1 | Ingest | 原始文档 | 归一化+分块+去重文档 | ❌ |
| 2 | Enrich | 归一化文档 | 实体+关系+冲突处理 | ✅ (可选) |
| 3 | Index | 编译产物 | 可检索索引 | ❌ |

**Pass 2 (Enrich) 是可选的**——这是 3-Pass vs 5-Pass 的核心区别：
- 默认：Ingest → Index，纯检索路径，零 LLM 成本
- 按需：Ingest → Enrich → Index，开启知识增强

### 为什么从 5-Pass 简化到 3-Pass

| 维度 | 5-Pass | 3-Pass |
|------|--------|--------|
| LLM 调用 | Extract+Resolve+Compile 3 次 | Enrich 1 次（可选） |
| 编译成本 | 500 页 → $50-200 | 500 页 → $5-20（或 $0 如果跳过 Enrich） |
| 首次可检索 | 分钟级 | 秒级 |
| 增量更新 | 极难（5 步依赖链） | 可行（每步独立） |
| 5 分钟测试 | ❌ 做不到 | ✅ 默认路径零成本 |

5-Pass 的 Extract→Resolve→Compile 三个 Pass 被 Enrich 一个 Pass 替代，因为：
- **Extract 和 Resolve 天然耦合**：实体提取和消歧是一步操作
- **Compile 的核心就是冲突处理**：不需要独立 Pass
- **Wiki 页面生成**可以在 Enrich 中完成，不需要单独 Pass

### Enrich Pass 内部流程

```
归一化文档
  │
  ├─→ Step 1: Entity Extraction (NER / LLM)
  │         → Entity + confidence + source_doc
  │
  ├─→ Step 2: Relation Extraction
  │         → EntityRelation + confidence + source_doc
  │
  ├─→ Step 3: Entity Disambiguation
  │         → 合并同一实体的多个提及
  │
  └─→ Step 4: Conflict Resolution
            → merge / keep_both / flag
```

### 冲突处理

| 冲突类型 | 策略 | 示例 |
|---------|------|------|
| 完全一致 | merge | "巴黎是法国首都" × 3 源 → 合并一条 |
| 不同但不矛盾 | keep_both | "iPhone 15 2023年9月发布" + "中国10月发布" → 双保留 |
| 直接矛盾 | flag | "地球是圆的" vs "地球是平的" → 标记等仲裁 |

### 增量编译（Phase 1）

```
新文档到达
  │
  ├─→ Ingest Pass: 去重 → 分块
  │
  ├─→ Enrich Pass: 提取新实体/关系 → 与已有图合并 → 冲突处理
  │
  └─→ Index Pass: 只索引新增/变更的编译产物
```

关键设计：
- 每个编译产物记录 `source_docs[]` 和 `compiled_at`
- 新文档只触发相关实体的重编译，不是全量
- 增量编译是**核心卖点**——GraphRAG 社区最大痛点就是全量重建

---

## Agent 原生接入

### Client 接口模式

Vela 采用 Hybrid Client 架构（类似 docker CLI）：

```go
// Client 接口 — CLI 和 MCP Server 共用，杜绝逻辑分叉
type Client interface {
    Store(ctx, StoreParams) → StoreResult
    Find(ctx, FindParams) → FindResult
    Compile(ctx, CompileParams) → CompileResult
    CompileStatus(ctx, CompileStatusParams) → CompileStatusResult
    GetEntity(ctx, GetEntityParams) → GetEntityResult
    QueryEntities(ctx, QueryEntitiesParams) → QueryEntitiesResult
}
```

| 实现 | 场景 | 说明 |
|------|------|------|
| **LocalClient** | 默认，零配置 | in-process 直接调用 engine/adapter/graph |
| **HTTPClient** | `--server URL` | 远程模式，REST API 调用 Vela 服务器 |

**关键设计**：MCP Server 的 `HandleToolCall` 也走 Client 接口。本地模式下 MCP 直接调 LocalClient，远程模式下 MCP 调 HTTPClient——Agent 不需要知道后端在哪里。

### CLI 命令结构

```
vela serve                    # 启动服务器（REST + MCP）
vela store --collection NAME  # 写入文档（自动 embedding）
vela find "query"             # 检索（hybrid/bm25/knn + rerank）+ filters
vela compile --collection NAME # 触发知识编译（异步，默认同步等待）
vela entity get|query|neighbors # 实体图操作
vela eval --dataset beir-sample # 评测检索质量
vela version                  # 版本信息
```

**全局 Flags**：`--server URL`（远程模式）、`--output json|table`、`--config FILE`、`--verbose`

### Embedding 服务

| 实现 | 适用场景 | 说明 |
|------|---------|------|
| **HashEmbedder** | 默认，零配置 | FNV-1a → xorshift64 → 归一化，确定性非零向量 |
| **OpenAIEmbedder** | 生产环境 | OpenAI-compatible API，真实语义向量 |

**设计选择**：默认 HashEmbedder 让 kNN/hybrid 搜索开箱即用，无需 API Key。生产环境切换到 OpenAIEmbedder 获得真实语义质量。

### MCP Server

Vela 内置 MCP Server，提供四个工具：

| Tool | 功能 | 参数 |
|------|------|------|
| `vela-store` | 写入文档 | collection, documents[], source |
| `vela-find` | 查询编译产物 | query, mode, top_k, filters |
| `vela-compile` | 触发知识编译 | collection, options |
| `vela-compile-status` | 查询编译状态 | job_id |

MCP Transport 支持：stdio / SSE / HTTP

### Skill 定义

Vela 提供 YAML 格式的 Skill 定义，兼容主流 Agent 平台：

```yaml
# skill/vela-knowledge-query.yaml
name: vela-knowledge-query
version: "0.1.0"
description: Query compiled knowledge and entity relationships
author: chicogong
tools:
  - name: vela-store
    description: Store documents into Vela for compilation and retrieval
    parameters:
      collection: { type: string, required: true }
      documents: { type: array, required: true }
      source: { type: string }
  - name: vela-find
    description: Find compiled knowledge by query
    parameters:
      query: { type: string, required: true }
      mode: { type: string, enum: [hybrid, bm25, knn], default: hybrid }
      top_k: { type: integer, default: 10 }
  - name: vela-compile
    description: Compile documents into structured knowledge
    parameters:
      collection: { type: string, required: true }
      enable_enrich: { type: boolean, default: true }
      conflict_strategy: { type: string, enum: [merge, keep_both, flag], default: merge }
```

### Tool Calling (Function Calling)

Vela 的 REST API 兼容 OpenAI Function Calling 格式：

```json
{
  "tools": [
    {
      "type": "function",
      "function": {
        "name": "vela_find",
        "description": "Find compiled knowledge by query",
        "parameters": {
          "type": "object",
          "properties": {
            "query": { "type": "string" },
            "mode": { "type": "string", "enum": ["hybrid", "bm25", "knn"] }
          },
          "required": ["query"]
        }
      }
    }
  ]
}
```

---

## API 设计

### REST API（一等公民）

```
POST /v1/ingest          # 写入文档
POST /v1/search          # 检索编译产物
POST /v1/compile         # 触发编译
GET  /v1/compile/{id}    # 编译状态
GET  /v1/entities/{id}   # 获取实体 + N-hop 关系
POST /v1/entities/query  # 按条件查询实体
DELETE /v1/documents     # 删除文档
```

### gRPC API（辅助）

ANRP 协议定义的 4 服务 8 RPC，适合微服务间调用和批量操作。

### MCP API（一等公民）

通过 stdio/SSE/HTTP transport，AI Agent 可自主发现 Vela 的能力并调用。

---

## Go 语言选择

**判定：可以用，需要工程纪律**

| 维度 | Go | Rust | C++ |
|------|-----|------|-----|
| 开发效率 | 高 | 低 | 低 |
| GC pause (Go 1.24) | <100μs (16GB 堆内) | 无 | 无 |
| 云原生生态 | 最强 | 中 | 弱 |
| 开源贡献门槛 | 低 | 高（borrow checker） | 高 |
| Weaviate 验证 | ✅ Go 构建了成功的向量 DB | — | — |

**GC 缓解策略**：
1. 检索热路径减少堆分配，使用 `sync.Pool` 复用对象
2. 设置 `GOMEMLIMIT` 和 `GOGC` 调优
3. 基准测试持续监控 GC pause，p99 < 100μs SLO
