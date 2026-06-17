# Vela 竞品深度分析

> 基于对 Milvus / Qdrant / Weaviate / Vespa / Meilisearch / Infinity / LightRAG / KAG / RAGFlow 的架构调研、API 实测、RAG 趋势研究

---

## 一、竞品总览

| 产品 | 定位 | Stars | 语言 | 核心能力 | 与 Vela 关系 |
|------|------|-------|------|---------|-------------|
| **Infinity** | AI原生数据库 | 4.5K | C++20 | 4路混合检索 | **最直接竞品**，但不做编译 |
| **LightRAG** | GraphRAG | 29K | Python | 双层知识图谱 | 实体图谱层可互补 |
| **KAG** | 知识增强生成 | 8K | Python | 逻辑推理+KG | 编译层可互补 |
| **RAGFlow** | 全栈RAG | 82K | Go+Python | 文档解析+检索+生成 | 上层应用，不是引擎 |
| **Milvus** | 云原生向量数据库 | 30K | Go+C++ | 10亿级向量 | L1 互补 |
| **Qdrant** | 高性能向量搜索 | 22K | Rust | Payload-aware HNSW | L1 互补 |
| **Weaviate** | 模块化AI搜索 | 12K | Go | 自动向量化+GraphQL | L1 竞品 |
| **Vespa** | 全栈搜索推理 | 5.8K | Java+C++ | 4阶段排序 | L1 竞品 |
| **Meilisearch** | 开箱即用搜索 | 49K | Rust | 极简API | 易用性对标 |

---

## 二、最直接竞品：Infinity

### 做得好的

- **4 路混合检索**：Dense + Full-text + Sparse + Tensor(ColBERT)，在单一引擎内原生支持
- **C++20 性能**：HNSW ~0.1ms，全文 ~1ms，混合 ~2ms
- **单 binary 部署**：零外部依赖，RocksDB 元数据 + 自研列式存储
- **RAGFlow 集成**：作为 RAGFlow 的高性能后端

### 做不到的（= Vela 的机会）

| Infinity 做不到 | Vela 可以做的 |
|-----------------|--------------|
| 无知识编译 | **3-Pass 编译**：编译一次持续使用 |
| 无实体图谱 | **引擎级图谱**：N-hop < 10ms |
| 无推理增强 | **检索+推理**：不只是召回，还能推理关系 |
| 无 MCP/Skill | **Agent 原生**：AI Agent 自主发现调用 |
| 无增量编译 | **增量友好**：只编译变更文档 |
| C++ 门槛高 | **Go 易贡献**：更广的开源社区参与 |

### Infinity 的风险信号

- **3 人核心团队**：1227+318+268 commits，外部贡献者少
- **Stars 增速放缓**：月增从数百降至 30-50
- **重心在 RAGFlow**：82K stars 的 RAGFlow 才是真产品
- **集群不成熟**：failover 未实现，数据 race bug 多
- **无后续融资**：天使轮后无公开融资

**关键结论**：Infinity 是检索引擎，Vela 是知识编译器。两者不直接竞争——Vela 甚至可以用 Infinity 做 L1 检索后端。

---

## 三、逐产品分析

### 3.1 Milvus — 云原生向量数据库

**做得好的**：存算分离、10 亿级向量、HybridSearch v2.4+ RRF
**做得差的**：全文极弱、无 Embedding、无 Reranker、运维复杂
**Vela 的切入**：L1 互补——Milvus 做向量存储，Vela 做编译+图

### 3.2 Qdrant — 高性能向量搜索引擎

**做得好的**：Rust 单 binary、Payload-aware HNSW、量化丰富
**做得差的**：分布式不成熟、无 Embedding、无 Reranker
**Vela 的切入**：L1 互补——Qdrant 做向量检索，Vela 做编译+图

### 3.3 Weaviate — 模块化语义搜索引擎

**做得好的**：自动向量化、GraphQL API、内置 RAG、多租户
**做得差的**：标量过滤弱、HNSW 全内存、无内置 Reranker
**Vela 的切入**：Weaviate 偏"数据库"而非"编译器"——无知识编译、无策略可插拔

### 3.4 Vespa — 全栈搜索与推理引擎

**做得好的**：4 阶段排序最灵活、ONNX 推理、实时索引
**做得差的**：学习曲线最陡、运维最复杂、无自动向量化
**Vela 的切入**：Vespa = "能力强但太难用"，Vela = "专注编译但易上手"

### 3.5 Meilisearch — 开箱即用搜索引擎

**做得好的**：API 极简、<50ms p99、Typo 容错
**做得差的**：向量能力有限、无自定义排序、无 Reranker
**Vela 的切入**：Meilisearch 证明了"极简 API"的价值，Vela 借鉴到编译场景——5 分钟体验编译

### 3.6 LightRAG — GraphRAG 双层检索

**做得好的**：双层知识图谱、增量更新、EMNLP 论文验证
**做得差的**：Python 性能受限、NetworkX 规模天花板、无编译概念
**Vela 的切入**：LightRAG 的图是 Python 框架层，Vela 的图是 Go 引擎级——延迟量级差

### 3.7 KAG — 知识增强生成

**做得好的**：Schema 约束 KG、逻辑推理、蚂蚁+浙大
**做得差的**：Python 门槛、推理成本高、无编译积累
**Vela 的切入**：KAG 做推理，Vela 做编译——编译给推理提供更高质量的输入

### 3.8 RAGFlow — 全栈 RAG 平台

**做得好的**：端到端 RAG（解析+分块+检索+生成）、82K stars
**做得差的**：无知识编译、无实体图谱遍历、无 MCP 集成
**Vela 的切入**：RAGFlow 是应用层，Vela 是引擎层。RAGFlow 可用 Vela 做编译后端

---

## 四、竞品共同 Gap — Vela 的差异化空间

### 4.1 所有竞品都没有的能力

| 能力 | 说明 | Vela 如何实现 |
|------|------|-------------|
| **知识编译** | 没有一家做"编译一次持续使用"的知识积累 | 3-Pass Pipeline (L3) |
| **引擎级实体图** | LightRAG/KAG 是 Python 框架层，性能受限 | Go 引擎级，N-hop < 10ms |
| **Agent 原生接入** | 没有一家提供 MCP Server + Skill 定义 | MCP + Skill + Function Calling |
| **增量编译** | GraphRAG 最大痛点是全量重建 | 只编译变更文档 |

### 4.2 3 个"不是差异化"的能力

| 能力 | 为什么不是差异化 | Vela 怎么处理 |
|------|----------------|-------------|
| **混合检索** | 6 家竞品全有，ES 原生 30 行搞定 | 保留实现，不作为核心卖点 |
| **Strategy 可插拔** | 设计模式不是差异化，是工程基础 | 保留接口，不作为核心卖点 |
| **内置 Reranker** | 3 种实现（CrossEncoder / TEI / Jina），覆盖自部署和云端场景 | 保留接口，不作为核心卖点 |

---

## 五、Vela 的竞争定位

```
                        知识智能
                            ▲
                            │
     RAGFlow ●              │
     LightRAG ●             │         ● Vela
              KAG ●         │      （可编译检索引擎）
                            │
  ──────────────────────────┼──────────────────▶ 检索能力
                            │
              Meilisearch ● │
                    Qdrant ●│
                   Milvus ● │
                Weaviate ● │
                   ES ●    │
               Infinity ●  │
                    Vespa ●│
```

**Vela 是唯一同时具备"检索能力"和"知识智能"的引擎。**

- 纯检索引擎（ES/Qdrant/Milvus/Infinity/Vespa）：找得快，但不理解知识
- 纯智能框架（LightRAG/KAG）：能推理，但受 Python 性能限制
- 全栈 RAG（RAGFlow）：能端到端，但不做编译积累
- **Vela**：编译知识 + 引擎级图谱 + 委托检索 = "Retrieval's LLVM"

---

## 六、Vela 不做什么

| 不做 | 原因 | 替代 |
|------|------|------|
| 自建向量索引 | HNSW/IVF 已有成熟实现 | Adapter 对接 ES/Infinity/Qdrant |
| 自建 BM25 倒排 | Lucene/ES 的 BM25 已是工业标准 | ES/Infinity Adapter |
| 做"轻量 ES" | ZincSearch 陷阱：天花板 = ES 部分用户 | Vela 做编译，不做"轻量检索" |
| 分布式存储 | Milvus 已做存算分离 | Vela 是编译引擎，存储委托 Adapter |
| 10 亿级数据 | 这是向量数据库的战场 | Vela 聚焦 < 1 亿文档的知识场景 |
| SQL 查询 | 不是数据库 | 标量过滤通过 Filter 表达式 |

---

## 七、失败教训与成功模式

### 失败教训

| 项目 | 失败原因 | Vela 的避坑 |
|------|---------|------------|
| **ZincSearch** | "轻量 ES"天花板 | 不做"轻量 Infinity"，做"编译器" |
| **Sonic** | 协议选择错误（仅 WebSocket） | REST-first + MCP + gRPC 三路覆盖 |
| **Pinecone** | 纯向量 DB 被双向挤压 | 不做纯向量，做编译+图+检索 |
| **孤儿层** | LangChain/ES 吸收中间层 | 编译能力 LangChain/ES 短期做不了 |

### 成功模式

| 项目 | 成功原因 | Vela 的借鉴 |
|------|---------|------------|
| **Qdrant** | 单点极致（Rust + HNSW） | 专注编译+图，不做全栈 |
| **Meilisearch** | 5 分钟开箱体验 | 默认路径零 LLM 成本，5 分钟可编译 |
| **RAGFlow** | 解决真痛点（端到端 RAG） | 解决"知识无法积累"的真痛点 |

---

## 八、CLI 体验竞品对比

### 8.1 各竞品 CLI 现状

| 产品 | CLI 形态 | 命令覆盖 | 模式 | 语言 | 5 分钟可体验 |
|------|---------|---------|------|------|------------|
| **Vela** | `vela` 原生 CLI | store / find / compile / entity / eval / serve / version | **Hybrid（LocalClient 进程内 + HTTPClient 远程）** | Go | ✅ 零配置 |
| **LightRAG** | `lightrag-hku[api]` 启动 server + 第三方 `lightrag-cli`（`lg`） | query / doc / graph / health / config | 仅远程（需先启 server） | Python + Go(第三方) | ❌ 需 pip install + 启动 server |
| **RAGFlow** | `ragflow-cli` | 用户管理 / 服务监控 / 数据集管理 | 仅远程（需 admin server） | Python | ❌ 仅管理操作，无检索/编译 |
| **Infinity** | `infinity_emb v2`（仅模型部署） | 模型配置 | 仅服务部署 | Python | ❌ 无用户检索/写入 CLI |
| **Weaviate** | 无官方 CLI（有 `weaviate-cli` 社区工具，仅集群管理） | 集群 / 备份 / schema | 仅运维 | Go(社区) | ❌ 无检索/写入操作 |
| **Milvus** | `birdwatcher`（仅运维调试） | 集群状态 / 配置 / checkpoint | 仅运维 | Go | ❌ 无用户操作 |
| **Qdrant** | 无官方 CLI（REST API + Web Dashboard） | — | — | — | ❌ 依赖 HTTP/API |
| **Vespa** | `vespa` CLI | deploy / query / document / status | 仅远程（需 Vespa 服务） | Java | ❌ 需部署整套集群 |
| **KAG** | 无 CLI | — | — | Python | ❌ 纯 SDK 调用 |
| **Meilisearch** | `meilisearch` binary（server-only） | — | 仅服务启动 | Rust | ⚠️ 需 curl 调 API |

### 8.2 关键发现：Hybrid CLI 是空白赛道

**所有竞品的 CLI 都是单模式**——要么纯远程（需要先部署服务），要么纯运维（只管集群不管数据），要么干脆没有 CLI。

```
                    进程内 (零配置)
                        ▲
                        │
                        │  ★ Vela Hybrid
                        │  （默认进程内，--server 切远程）
                        │
   ─────────────────────┼─────────────────────▶ 远程 (需服务)
                        │
     LightRAG-cli ●     │
     Vespa CLI ●        │
     ragflow-cli ●      │
                        │
     Weaviate-cli ●     │  （运维类）
     birdwatcher ●      │
```

### 8.3 Vela CLI 的 3 层差异化

| 差异化 | 具体表现 | 竞品现状 |
|--------|---------|---------|
| **1. 零配置进程内** | `vela find "query"` 直接执行，不需要启动任何服务 | LightRAG/Vespa/RAGFlow 都需要先启动 server |
| **2. 无缝切换远程** | `vela find "query" --server http://vela.prod` 一行切换到生产 | 需要换工具（curl/SDK）或换命令 |
| **3. MCP 共享路径** | CLI 和 MCP Server 走同一个 Client 接口，行为一致 | 各家 CLI 和 API 是两套独立实现 |

### 8.4 体验对比示例

**场景：写入 100 条文档 → 编译 → 检索**

```bash
# Vela（3 条命令，零配置）
vela store --collection docs < data.jsonl
vela compile --collection docs
vela find "知识图谱如何构建" --collection docs

# LightRAG（5+ 步骤，需先启 server）
pip install "lightrag-hku[api]"
lightrag-server --port 9621 &     # 后台启动
lg doc insert --file data.jsonl    # 第三方 CLI
lg query "知识图谱如何构建"         # 第三方 CLI
# 无编译步骤，无实体图遍历

# RAGFlow（无 CLI 支持，必须走 Web UI）
docker compose up -d               # 启动全套服务
# 打开浏览器操作... 无法命令行完成

# Infinity（无用户 CLI，需 curl）
curl -X POST localhost:23820/api/index/create -d '...'
curl -X POST localhost:23820/api/index/insert -d '...'
curl -X POST localhost:23820/api/search -d '...'
# 无编译，无图谱
```

### 8.5 CLI 设计哲学对标

| 哲学 | Vela | Docker（对标对象） | Meilisearch |
|------|------|-------------------|-------------|
| 默认本地 | `vela find` 进程内 | `docker run` 本地 | `meilisearch` 本地 |
| 切换远程 | `--server URL` | `-H tcp://host:port` | ❌ 无 |
| 单 binary | ✅ Go 编译 | ✅ Go 编译 | ✅ Rust 编译 |
| 子命令风格 | cobra 子命令 | cobra 子命令 | ❌ 仅 server |
| 输出双格式 | table / json + TTY 自动检测 | ❌ 仅 json | ❌ 仅 json |

**结论**：Vela 的 Hybrid CLI 借鉴了 Docker 的 `--host` 模式，但在 RAG/检索领域这是**首创**。没有任何竞品提供"本地进程内零配置 + 一行切远程"的体验。这直接解决了开源项目的第一道门槛：**5 分钟可体验**。
