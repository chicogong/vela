# 开源搜索/检索系统架构深度研究报告

> 研究范围：Milvus、Qdrant、Weaviate、Vespa、Meilisearch、Nixiesearch
> 研究维度：核心架构、查询处理流水线、API 设计模式、混合搜索支持、性能优化技术、扩展模型、能力边界（Gap）

---

## 目录

1. [Milvus — 云原生向量数据库](#1-milvus--云原生向量数据库)
2. [Qdrant — 高性能 Rust 向量搜索引擎](#2-qdrant--高性能-rust-向量搜索引擎)
3. [Weaviate — 模块化语义搜索引擎](#3-weaviate--模块化语义搜索引擎)
4. [Vespa — 全栈搜索与推理引擎](#4-vespa--全栈搜索与推理引擎)
5. [Meilisearch — 开箱即用的搜索引擎](#5-meilisearch--开箱即用的搜索引擎)
6. [Nixiesearch — 无状态云原生搜索](#6-nixiesearch--无状态云原生搜索)
7. [综合对比分析](#7-综合对比分析)

---

## 1. Milvus — 云原生向量数据库

### 1.1 核心架构

Milvus 采用**存算分离**的云原生架构，整体分为 4 层：

```
┌─────────────────────────────────────────────┐
│            Access Layer (接入层)              │
│   ┌─────────┐  ┌──────────┐  ┌──────────┐   │
│   │ Proxy   │  │ Proxy    │  │ Proxy    │   │
│   └────┬────┘  └────┬─────┘  └────┬─────┘   │
│        │            │             │          │
├────────┼────────────┼─────────────┼──────────┤
│        │     Coordinator Layer    │          │
│        ▼         (协调层)         ▼          │
│   ┌─────────┐  ┌──────────┐  ┌──────────┐  │
│   │ RootCoord│  │QueryCoord│  │DataCoord │  │
│   └────┬────┘  └────┬─────┘  └────┬─────┘  │
│        │            │             │          │
├────────┼────────────┼─────────────┼──────────┤
│        │      Worker Layer       │          │
│        ▼         (工作层)         ▼          │
│   ┌─────────┐  ┌──────────┐  ┌──────────┐  │
│   │QueryNode │  │DataNode  │  │IndexNode │  │
│   └────┬────┘  └────┬─────┘  └────┬─────┘  │
│        │            │             │          │
├────────┼────────────┼─────────────┼──────────┤
│        │      Storage Layer       │          │
│        ▼         (存储层)         ▼          │
│   ┌─────────┐  ┌──────────┐  ┌──────────┐  │
│   │MetaStore │  │LogBroker │  │ObjStorage│  │
│   │(etcd)    │  │(Pulsar/Kafka)│(MinIO/S3)│ │
│   └─────────┘  └──────────┘  └──────────┘  │
└─────────────────────────────────────────────┘
```

**四层架构详解：**

| 层级 | 组件 | 职责 |
|------|------|------|
| **接入层** | Proxy | 请求路由、SQL 解析、结果聚合、负载均衡 |
| **协调层** | RootCoord | DDL 操作（建库/建表/索引管理） |
| | QueryCoord | QueryNode 调度、Segment 负载均衡、副本管理 |
| | DataCoord | 数据写入协调、Segment 管理（flush/compaction） |
| **工作层** | QueryNode | 执行搜索/查询，加载 Segment 到内存 |
| | DataNode | 消费 WAL 日志，写 Segment，触发 Flush |
| | IndexNode | 构建向量索引（HNSW/IVF/DiskANN） |
| **存储层** | MetaStore (etcd) | 元数据持久化 |
| | LogBroker (Pulsar/Kafka) | WAL 日志，保障写入持久性和恢复 |
| | ObjStorage (MinIO/S3) | Segment 文件和索引文件持久化 |

**Segment 数据模型：**

- **Growing Segment**：数据写入时先进入 Growing Segment，支持实时搜索
- **Sealed Segment**：Growing Segment 达到阈值后 Flush 为 Sealed Segment，构建索引
- 每个 Segment 独立索引，搜索时跨 Segment 并行执行后合并结果

### 1.2 查询处理流水线

```
Client Request
      │
      ▼
┌──────────┐    ┌──────────────┐    ┌───────────────┐
│  Proxy   │───▶│  Parse SQL/  │───▶│  Route to     │
│          │    │  gRPC CMD    │    │  QueryNodes   │
└──────────┘    └──────────────┘    └───────┬───────┘
                                            │
                    ┌───────────────────────┤
                    ▼                       ▼
           ┌──────────────┐       ┌──────────────┐
           │  QueryNode 1 │       │  QueryNode 2 │
           │  (Seg A,B)   │       │  (Seg C,D)   │
           │  ① Load Seg  │       │  ① Load Seg  │
           │  ② Scan Index│       │  ② Scan Index│
           │  ③ Top-K     │       │  ③ Top-K     │
           └──────┬───────┘       └──────┬───────┘
                  │                       │
                  └───────────┬───────────┘
                              ▼
                    ┌──────────────┐
                    │  Proxy       │
                    │  Reduce/Merge│
                    │  Global Top-K│
                    └──────────────┘
```

**查询执行流程：**

1. **Proxy 接收请求** → 解析 gRPC 命令，确定目标 Collection
2. **路由分发** → 根据 Segment 分布，将子请求路由到对应 QueryNode
3. **QueryNode 执行** → 在本地 Segment 上执行向量搜索（HNSW/IVF）+ 标量过滤
4. **结果归并** → Proxy 对各 QueryNode 返回的 Top-K 做全局 Reduce，返回最终结果

**MPP 执行模型：** 搜索请求按 Segment 切分到不同 QueryNode 并行执行（类似 MapReduce），Proxy 负责结果归并。

### 1.3 API 设计模式

Milvus **仅提供 gRPC API**（REST API 通过 Attu 等第三方工具间接提供）：

```protobuf
// Collection 管理
CreateCollection(CreateCollectionRequest) returns (Status)
DropCollection(DropCollectionRequest) returns (Status)
DescribeCollection(DescribeCollectionRequest) returns (CollectionSchema)

// 数据操作
Insert(InsertRequest) returns (MutationResult)
Delete(DeleteRequest) returns (MutationResult)
Upsert(UpsertRequest) returns (MutationResult)

// 搜索
Search(SearchRequest) returns (SearchResults)
HybridSearch(HybridSearchRequest) returns (SearchResults)  // v2.4+

// 查询（标量）
Query(QueryRequest) returns (QueryResults)
```

**HybridSearch API 设计（v2.4+）：**

```protobuf
message HybridSearchRequest {
  string collection_name = 1;
  repeated SearchRequest requests = 2;    // 多路向量搜索
  RankerConfig ranker = 3;                // 融合策略
  int64 topk = 4;
}

message RankerConfig {
  oneof ranker {
    WeightedRankerConfig weighted = 1;    // 加权融合
    RRFRankerConfig rrf = 2;             // Reciprocal Rank Fusion
  }
}
```

**设计特点：**
- 强类型、Schema-First 设计
- 支持多向量字段（同一 Collection 可有多个 Vector Field）
- HybridSearch 通过多路 Search + Ranker 的组合模式实现
- PyMilvus SDK 封装了 gRPC 调用，提供 Pythonic API

### 1.4 混合搜索支持

**架构层面：** Milvus v2.4+ 支持真正的混合搜索，核心设计为**多向量字段 + 融合排序器**：

```
┌──────────────────────────────────────────────┐
│           HybridSearchRequest                │
│                                              │
│  ┌─────────┐  ┌─────────┐  ┌─────────────┐  │
│  │Search 1 │  │Search 2 │  │Search 3     │  │
│  │(dense)  │  │(sparse  │  │(dense       │  │
│  │         │  │ BM25)   │  │ image)      │  │
│  └────┬────┘  └────┬────┘  └──────┬──────┘  │
│       │            │              │          │
│       ▼            ▼              ▼          │
│  ┌────────────────────────────────────┐      │
│  │        Ranker (融合排序)           │      │
│  │  WeightedRanker / RRFRanker        │      │
│  └────────────────────────────────────┘      │
└──────────────────────────────────────────────┘
```

- **BM25 支持**：v2.4 引入 Sparse Vector 字段类型，支持 BM25 稀疏向量表示
- **多路融合**：WeightedRanker（加权平均）和 RRFRanker（倒数排名融合）
- **标量过滤**：搜索时可在向量搜索前后叠加标量过滤条件（`expr` 参数）

### 1.5 性能优化技术

| 技术 | 描述 |
|------|------|
| **多级索引** | FLAT → IVF_FLAT → IVF_SQ8 → IVF_PQ → HNSW → DiskANN，按场景选择精度/速度平衡 |
| **IVF_PQ 量化** | 乘积量化，将向量压缩至原始 1/4~1/8 大小，牺牲精度换内存效率 |
| **HNSW 内存索引** | 图索引，O(log n) 搜索延迟，适合高精度场景 |
| **DiskANN 磁盘索引** | 内存只保留压缩向量（PQ），磁盘存储全量向量，支持 10 亿级数据集 |
| **Segment 并行** | 跨 Segment 并行搜索 + Proxy Reduce，MPP 模式 |
| **Knowhere 抽象层** | 统一的向量索引抽象层，支持 GPU 索引（GPU_IVF_FLAT, GPU_IVF_PQ, GPU_BRUTE_FORCE） |
| **一致性级别** | 支持 Strong/Session/Bounded/Eventually 四级一致性，可按场景取舍延迟 |
| **Replica Group** | QueryNode 可组成副本组，读请求可水平扩展 |

### 1.6 扩展模型

```
                    ┌──────────────────────┐
                    │   Kubernetes 集群    │
                    │                      │
  ┌─────────────┐   │  ┌────────────────┐   │
  │ Proxy × N   │◀──┤  │  水平扩展      │   │
  └─────────────┘   │  │  (无状态)      │   │
                    │  └────────────────┘   │
  ┌─────────────┐   │                      │
  │QueryNode×N  │◀──┤  按 Segment 数量    │
  └─────────────┘   │  水平扩展            │
                    │                      │
  ┌─────────────┐   │                      │
  │DataNode × N │◀──┤  按写入吞吐量      │
  └─────────────┘   │  水平扩展            │
                    │                      │
  ┌─────────────┐   │                      │
  │IndexNode×N  │◀──┤  按索引构建量      │
  └─────────────┘   │  水平扩展            │
                    │                      │
  ┌─────────────┐   │                      │
  │etcd (3节点) │───┤  元数据（固定）    │
  │Pulsar/Kafka │───┤  WAL（外部集群）   │
  │MinIO/S3     │───┤  对象存储（外部）  │
  └─────────────┘   └──────────────────────┘
```

- **各组件独立扩缩容**：QueryNode/DataNode/IndexNode/Proxy 均为无状态，可独立水平扩展
- **依赖外部存储**：etcd + Pulsar/Kafka + MinIO/S3 为外部依赖
- **Kubernetes 原生**：提供 Milvus Operator，支持 Helm 部署
- **部署模式**：Standalone（单机，用嵌入式 etcd + MinIO）vs Cluster（分布式，依赖外部组件）

### 1.7 能力边界（Gap）

| 问题 | 说明 |
|------|------|
| **全文检索弱** | BM25 仅通过稀疏向量间接支持，无原生的倒排索引和分词器 |
| **无内置 Embedding** | 不提供向量化的能力，需外部模型生成向量后写入 |
| **不支持 JOIN/复杂标量查询** | 标量过滤仅支持简单表达式，无 SQL JOIN 能力 |
| **运维复杂度高** | 依赖 etcd + Pulsar/Kafka + MinIO/S3，集群模式运维门槛高 |
| **写入延迟** | 数据需经 WAL → Growing Segment → Sealed Segment 流程，强一致性下延迟较高 |
| **无聚合/分组** | 不支持 SQL 聚合（GROUP BY / SUM / AVG 等） |
| **内存消耗大** | HNSW 索引全内存，大规模数据集成本高 |

---

## 2. Qdrant — 高性能 Rust 向量搜索引擎

### 2.1 核心架构

Qdrant 采用**单二进制 + 集合模型**的设计哲学：

```
┌─────────────────────────────────────────────────┐
│                  Qdrant Binary                    │
│                   (Rust)                          │
│                                                   │
│  ┌─────────────────────────────────────────────┐ │
│  │              Collection Manager              │ │
│  │                                              │ │
│  │  ┌──────────────┐  ┌──────────────┐         │ │
│  │  │  Collection  │  │  Collection  │         │ │
│  │  │     "docs"   │  │   "images"  │         │ │
│  │  │              │  │              │         │ │
│  │  │ ┌──────────┐ │  │ ┌──────────┐ │         │ │
│  │  │ │ Shard 0  │ │  │ │ Shard 0  │ │         │ │
│  │  │ │(Segment) │ │  │ │(Segment) │ │         │ │
│  │  │ │┌────────┐│ │  │ │┌────────┐│ │         │ │
│  │  │ ││HNSW    ││ │  │ ││HNSW    ││ │         │ │
│  │  │ ││Graph   ││ │  │ ││Graph   ││ │         │ │
│  │  │ │├────────┤│ │  │ │├────────┤│ │         │ │
│  │  │ ││Payload ││ │  │ ││Payload ││ │         │ │
│  │  │ ││Index   ││ │  │ ││Index   ││ │         │ │
│  │  │ │├────────┤│ │  │ │├────────┤│ │         │ │
│  │  │ ││RocksDB ││ │  │ ││RocksDB ││ │         │ │
│  │  │ │└────────┘│ │  │ │└────────┘│ │         │ │
│  │  │ └──────────┘ │  │ └──────────┘ │         │ │
│  │  └──────────────┘  └──────────────┘         │ │
│  └─────────────────────────────────────────────┘ │
│                                                   │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐       │
│  │ REST API │  │ gRPC API │  │ WAL      │       │
│  │ (6333)   │  │ (6334)   │  │ (raft)   │       │
│  └──────────┘  └──────────┘  └──────────┘       │
└─────────────────────────────────────────────────┘
```

**核心组件：**

| 组件 | 职责 |
|------|------|
| **Collection** | 逻辑命名空间，包含多个 Shard（分片） |
| **Shard** | Collection 的水平分片，每个 Shard 包含一个或多个 Segment |
| **Segment** | 最小数据单元，包含 HNSW 图 + Payload 索引 + RocksDB 存储 |
| **HNSW Graph** | 向量索引，支持过滤感知的图遍历 |
| **Payload Index** | 倒排索引，支持 keyword/integer/float/bool/geo/full-text/datetime/UUID 类型 |
| **RocksDB** | 持久化存储引擎，存储原始向量和 Payload |
| **WAL** | 写前日志，保障数据持久性和崩溃恢复 |

**单二进制设计理念：**
- 一个 Rust 二进制包含所有功能，部署极简
- 单节点模式直接运行，分布式模式通过 Raft 共识
- 内存映射 + 量化实现大数据集支持

### 2.2 查询处理流水线

```
Client Request (REST/gRPC)
         │
         ▼
┌──────────────┐
│  API Layer   │  解析请求，验证参数
└──────┬───────┘
       │
       ▼
┌──────────────┐
│  Collection  │  确定目标 Collection/Shard
│  Resolver    │
└──────┬───────┘
       │
       ▼
┌──────────────────────────────────────────┐
│           Search Execution               │
│                                          │
│  ┌────────────────────────────────────┐  │
│  │  ① Pre-filtering (if applicable)  │  │
│  │     Apply payload index filter    │  │
│  │     → Candidate ID set           │  │
│  └────────────────┬───────────────────┘  │
│                   ▼                       │
│  ┌────────────────────────────────────┐  │
│  │  ② HNSW Traversal                 │  │
│  │     Enter point → neighbor walk   │  │
│  │     With payload-aware filtering  │  │
│  │     (one-stage optimization)      │  │
│  └────────────────┬───────────────────┘  │
│                   ▼                       │
│  ┌────────────────────────────────────┐  │
│  │  ③ Top-K Selection                │  │
│  │     Score + Sort + Return         │  │
│  └────────────────────────────────────┘  │
│                                          │
└──────────────────────────────────────────┘
       │
       ▼
┌──────────────┐
│  Response    │  格式化结果返回
└──────────────┘
```

**一阶段过滤优化：**

Qdrant 的核心优化是**在 HNSW 遍历过程中同步执行过滤**（而非先搜后滤），这得益于其 Payload Index 与 HNSW 图的深度集成：

- 传统方式：向量搜索 Top-K → 过滤 → 可能结果不足
- Qdrant 方式：遍历 HNSW 时检查每个节点的 Payload 条件，不满足则跳过
- 这使得**高选择性过滤**场景下性能提升显著

### 2.3 API 设计模式

Qdrant 提供 **REST + gRPC 双 API**：

**REST API（端口 6333）：**

```json
// 创建 Collection
PUT /collections/{name}
{
  "vectors": { "size": 128, "distance": "Cosine" },
  "sparse_vectors": { "bm25": {} }
}

// 插入数据
PUT /collections/{name}/points
{
  "points": [
    { "id": 1, "vector": {...}, "payload": {...} }
  ]
}

// 搜索
POST /collections/{name}/points/search
{
  "vector": [0.1, 0.2, ...],
  "filter": { "must": [{ "key": "city", "match": { "value": "Berlin" } }] },
  "limit": 10
}

// 混合搜索（Prefetch API）
POST /collections/{name}/points/query
{
  "prefetch": [
    { "query": [0.1, ...], "using": "dense", "limit": 20 },
    { "query": {"bm25": "search text"}, "using": "sparse", "limit": 20 }
  ],
  "query": { "fusion": "rrf" },
  "limit": 10
}
```

**gRPC API（端口 6334）：**

```protobuf
service Collections {
  rpc Create(CreateCollection) returns (CollectionOperationResponse);
  rpc Delete(DeleteCollection) returns (CollectionOperationResponse);
}

service Points {
  rpc Upsert(PointUpsert) returns (PointsOperationResponse);
  rpc Search(SearchPoints) returns (SearchResponse);
  rpc Query(QueryPoints) returns (QueryResponse);
}
```

**设计特点：**
- REST API 更适合开发调试，gRPC 更适合高性能生产环境
- Prefetch API 是混合搜索的核心：先并行执行多路搜索，再融合
- `query` 端点统一了 search/recommend/discover 等操作

### 2.4 混合搜索支持

**Prefetch + Fusion 模式：**

```
┌──────────────────────────────────────────────┐
│              Query Request                    │
│                                              │
│  prefetch: [                                 │
│    { query: dense_vec, using: "dense" },    │
│    { query: sparse_vec, using: "sparse" }   │
│  ]                                           │
│  query: { fusion: "rrf" }                   │
│  limit: 10                                   │
│                                              │
│  ┌───────────┐    ┌───────────┐             │
│  │ Prefetch 1│    │ Prefetch 2│             │
│  │ (dense    │    │ (sparse   │             │
│  │  HNSW)    │    │  BM25)    │             │
│  └─────┬─────┘    └─────┬─────┘             │
│        │                │                    │
│        ▼                ▼                    │
│  ┌──────────────────────────────────┐        │
│  │       Fusion (融合)              │        │
│  │   RRF / DBSF (dense-beta-        │        │
│  │   score-fusion)                  │        │
│  └──────────────────────────────────┘        │
└──────────────────────────────────────────────┘
```

- **稀疏向量**：支持 `sparse_vectors` 字段，可表示 BM25 稀疏向量
- **Full-text Payload Index**：v1.9+ 内置全文索引，自动分词 + BM25 评分
- **融合算法**：RRF（Reciprocal Rank Fusion）和 DBSF（Dense Beta Score Fusion）
- **Prefetch 嵌套**：支持多级 Prefetch，可构建复杂的搜索管道

### 2.5 性能优化技术

| 技术 | 描述 |
|------|------|
| **Scalar 量化 (int8)** | 将 float32 向量量化为 int8，内存减少 75%，搜索速度提升 2-3x |
| **Product 量化 (PQ128)** | 乘积量化，将向量压缩至 1/4~1/8，牺牲精度换内存 |
| **Binary 量化** | 将向量二值化，内存减少 32x，适合高维度模型（如 OpenAI ada） |
| **Payload-aware HNSW** | 遍历时同步过滤，避免先搜后滤的结果不足问题 |
| **mmap 支持** | 大数据集可通过 mmap 将向量映射到磁盘，减少内存占用 |
| **延迟删除** | 删除操作标记墓碑（tombstone），后台 Compaction 清理 |
| **RocksDB 存储** | LSM-Tree 写入优化，Payload 持久化高效 |
| **Wal 管道** | 批量写入优化，通过 WAL 批量提交提升吞吐 |

**量化效果对比：**

```
原始 (float32)  → 4 bytes / dim
Scalar (int8)   → 1 byte / dim  (75% 节省)
Product (PQ128) → ~0.5 byte / dim (87.5% 节省)
Binary          → 1 bit / dim   (96.9% 节省)
```

### 2.6 扩展模型

| 模式 | 说明 |
|------|------|
| **单节点** | 默认模式，一个二进制，适合开发和小规模部署 |
| **分布式模式** | Engineering Preview，基于 Raft 共识 |
| **分片** | Collection 可按 Shard 水平分片 |
| **副本** | 每个 Shard 可有多个副本，读请求可分散到副本 |

**注意：** 截至 2025 年，Qdrant 的分布式模式仍处于 Engineering Preview 阶段，生产环境建议使用单节点 + 外部分片策略，或使用 Qdrant Cloud。

### 2.7 能力边界（Gap）

| 问题 | 说明 |
|------|------|
| **分布式不成熟** | 分布式模式仍为 Engineering Preview，无法水平扩展 |
| **无内置 Embedding** | 不提供向量化能力，需外部模型 |
| **全文检索有限** | BM25 通过稀疏向量支持，无原生分词器和复杂文本处理 |
| **无 SQL 查询** | 标量查询通过 filter 表达式，不支持复杂聚合 |
| **单机内存限制** | 大规模数据集需依赖 mmap，性能下降明显 |
| **无实时索引更新** | HNSW 索引更新需重建或增量构建，延迟较高 |
| **不支持事务** | 无跨 Collection 的事务支持 |

---

## 3. Weaviate — 模块化语义搜索引擎

### 3.1 核心架构

Weaviate 采用 **Go + 向量模块**的架构：

```
┌──────────────────────────────────────────────────────┐
│                     Weaviate                          │
│                                                       │
│  ┌──────────────────────────────────────────────┐    │
│  │                 API Layer                     │    │
│  │   ┌────────┐  ┌──────┐  ┌──────┐            │    │
│  │   │GraphQL │  │ REST │  │gRPC  │            │    │
│  │   └───┬────┘  └──┬───┘  └──┬───┘            │    │
│  └───────┼──────────┼─────────┼─────────────────┘    │
│          │          │         │                       │
│  ┌───────┼──────────┼─────────┼─────────────────┐    │
│  │       │    Search / Query Layer              │    │
│  │       ▼          ▼         ▼                  │    │
│  │  ┌──────────────────────────────────────┐    │    │
│  │  │         Vector Index (HNSW)          │    │    │
│  │  │     + Binary Quantization           │    │    │
│  │  └──────────────────────────────────────┘    │    │
│  │  ┌──────────────────────────────────────┐    │    │
│  │  │         Inverted Index (BM25)        │    │    │
│  │  │     + Property Indexes               │    │    │
│  │  └──────────────────────────────────────┘    │    │
│  │  ┌──────────────────────────────────────┐    │    │
│  │  │    Generative Module (RAG)           │    │    │
│  │  └──────────────────────────────────────┘    │    │
│  └──────────────────────────────────────────────┘    │
│                                                       │
│  ┌──────────────────────────────────────────────┐    │
│  │            Vectorization Modules              │    │
│  │  ┌───────────────┐  ┌───────────────────┐    │    │
│  │  │text2vec-openai│  │text2vec-cohere    │    │    │
│  │  │text2vec-hugging│  │multi2vec-clip    │    │    │
│  │  │img2vec-neural │  │ref2vec-centroid  │    │    │
│  │  └───────────────┘  └───────────────────┘    │    │
│  └──────────────────────────────────────────────┘    │
│                                                       │
│  ┌──────────────────────────────────────────────┐    │
│  │            Storage Layer                      │    │
│  │  ┌───────────────┐  ┌───────────────────┐    │    │
│  │  │  LSM-Tree     │  │  Memtable + WAL    │    │    │
│  │  │  (Object/Mem) │  │  (Durability)      │    │    │
│  │  └───────────────┘  └───────────────────┘    │    │
│  └──────────────────────────────────────────────┘    │
└──────────────────────────────────────────────────────┘
```

**三层架构：**

| 层级 | 组件 | 职责 |
|------|------|------|
| **API 层** | GraphQL / REST / gRPC | 请求解析、认证、路由 |
| **搜索层** | Vector Index (HNSW) + Inverted Index (BM25) + Generative | 向量搜索 + 全文检索 + RAG 生成 |
| **存储层** | LSM-Tree + Memtable + WAL | 数据持久化、崩溃恢复 |

**Schema 驱动模型：**

Weaviate 是 **Schema-First** 设计，每个 Class（类似表）需预先定义 Schema：

```json
{
  "class": "Article",
  "vectorizer": "text2vec-openai",
  "properties": [
    { "name": "title", "dataType": ["text"] },
    { "name": "content", "dataType": ["text"] },
    { "name": "category", "dataType": ["text"] }
  ]
}
```

数据写入时，Weaviate 自动调用 `text2vec-openai` 模块将 `title + content` 文本向量化。

### 3.2 查询处理流水线

```
Client Request (GraphQL/REST/gRPC)
         │
         ▼
┌──────────────┐
│   API Layer  │  解析请求、认证、确定 Class
└──────┬───────┘
       │
       ▼
┌─────────────────────────────────────────────┐
│           Query Planner                      │
│                                              │
│  ┌────────────┐  ┌────────────┐             │
│  │ BM25 Search│  │ kNN Search│  (并行)     │
│  │ (Inverted  │  │ (HNSW     │             │
│  │  Index)    │  │  Index)   │             │
│  └─────┬──────┘  └─────┬─────┘             │
│        │                │                    │
│        ▼                ▼                    │
│  ┌──────────────────────────────────┐        │
│  │       Hybrid Fusion (RRF)        │        │
│  │   alpha: BM25 vs kNN 权重       │        │
│  └──────────────┬───────────────────┘        │
│                 ▼                             │
│  ┌──────────────────────────────────┐        │
│  │    Generative Module (可选)      │        │
│  │    RAG: prompt + 搜索结果       │        │
│  │    → LLM 生成回答              │        │
│  └──────────────────────────────────┘        │
└─────────────────────────────────────────────┘
       │
       ▼
┌──────────────┐
│   Response    │
└──────────────┘
```

**混合搜索的 `alpha` 参数：**

```
final_score = alpha × vector_score + (1 - alpha) × bm25_score

alpha = 1.0  → 纯向量搜索
alpha = 0.5  → 混合搜索（默认）
alpha = 0.0  → 纯 BM25 搜索
```

### 3.3 API 设计模式

Weaviate 提供 **GraphQL + REST + gRPC** 三套 API：

**GraphQL API（核心亮点）：**

```graphql
{
  Get {
    Article(
      hybrid: {
        query: "machine learning"
        alpha: 0.7
        properties: ["title", "content"]
      }
      limit: 10
    ) {
      title
      content
      category
      _additional {
        score
        explanation
        generate(
          singleResult: {
            prompt: "Summarize this article: {content}"
          }
        ) {
          singleResult
        }
      }
    }
  }
}
```

**REST API：**

```json
// 创建 Class
POST /v1/schema
{ "class": "Article", "vectorizer": "text2vec-openai", ... }

// 写入数据
POST /v1/objects
{ "class": "Article", "properties": { "title": "...", "content": "..." } }

// 批量导入
POST /v1/batch/objects
```

**gRPC API（v1.19+）：**

```protobuf
rpc Search(SearchRequest) returns (SearchResponse);
rpc BatchObjects(BatchObjectsRequest) returns (BatchObjectsResponse);
```

**设计特点：**
- GraphQL 是最强大的接口，支持嵌套查询、聚合、生成式搜索
- `hybrid` 关键字在 GraphQL 中直接表达混合搜索
- `_additional.generate` 将 RAG 能力嵌入查询语言
- REST 用于管理操作（CRUD Schema/Object）
- gRPC 用于高性能批量操作

### 3.4 混合搜索支持

**Hybrid Search 内部实现：**

```
                     hybrid query: "machine learning"
                              │
              ┌───────────────┴───────────────┐
              ▼                               ▼
    ┌─────────────────┐            ┌─────────────────┐
    │   BM25 Branch   │            │   kNN Branch    │
    │                 │            │                 │
    │  ① Tokenize    │            │  ① Vectorize    │
    │     query       │            │     query via   │
    │                 │            │     text2vec-*  │
    │  ② Scan        │            │                 │
    │     Inverted    │            │  ② Traverse    │
    │     Index       │            │     HNSW Graph  │
    │                 │            │                 │
    │  ③ Score        │            │  ③ Score        │
    │     BM25 TF-IDF │            │     Cosine/L2   │
    └────────┬────────┘            └────────┬────────┘
             │                               │
             └───────────┬───────────────────┘
                         ▼
              ┌─────────────────────┐
              │  RRF Fusion         │
              │  weighted by alpha  │
              └─────────────────────┘
```

- **自动向量化**：查询文本通过配置的 Vectorizer 模块自动转为向量
- **双路并行**：BM25 和 kNN 同时执行，RRF 融合
- **alpha 控制**：通过 `alpha` 参数精确控制向量与 BM25 的权重比例
- **生成式搜索**：搜索结果可直接送入 LLM（如 OpenAI）做 RAG

### 3.5 性能优化技术

| 技术 | 描述 |
|------|------|
| **HNSW + Binary Quantization** | 32x 压缩比，内存大幅减少，搜索速度提升 |
| **LSM-Tree 存储** | 写入优化，Memtable + WAL 保障持久性 |
| **自动向量化** | 数据写入时自动调 API 生成向量，减少客户端负担 |
| **多租户 Bucket** | 每个租户独立 HNSW 索引，避免跨租户干扰 |
| **异步索引构建** | 向量写入后异步构建 HNSW 索引，不阻塞写入 |
| **Goroutine 并发** | Go 原生协程，查询并行化天然高效 |
| **Cursor-based 分页** | 大结果集通过 cursor 分页，避免 offset 性能问题 |

### 3.6 扩展模型

| 模式 | 说明 |
|------|------|
| **单节点** | 开发和小规模使用 |
| **副本集群** | 多节点副本，读请求分散 |
| **多租户** | 每个租户独立 Bucket（HNSW 索引），按租户隔离 |
| **分片** | Class 可按 Shard 分布到不同节点 |

**多租户设计：**

```
┌─────────────────────────────────────┐
│           Weaviate Node             │
│                                     │
│  Class: Article                     │
│  ┌─────────┐  ┌─────────┐         │
│  │Tenant A │  │Tenant B │  ...     │
│  │ Bucket  │  │ Bucket  │         │
│  │(HNSW A) │  │(HNSW B) │         │
│  └─────────┘  └─────────┘         │
└─────────────────────────────────────┘
```

- 租户可动态激活/停用，停用时释放内存
- 适合 SaaS 多租户场景

### 3.7 能力边界（Gap）

| 问题 | 说明 |
|------|------|
| **无标量索引优化** | 标量过滤依赖全扫描或简单倒排，不如专用搜索引擎 |
| **不支持聚合** | 无 SQL 聚合能力（GROUP BY / SUM / AVG） |
| **向量模块依赖外部 API** | text2vec-openai 等需调用外部 API，有延迟和成本 |
| **写入性能一般** | LSM-Tree 写入尚可，但自动向量化增加延迟 |
| **无分布式事务** | 跨 Class 操作无事务保证 |
| **HNSW 内存消耗** | 全量 HNSW 索引常驻内存，大规模数据集成本高 |
| **GraphQL 学习曲线** | GraphQL 查询语法对非前端开发者不够友好 |

---

## 4. Vespa — 全栈搜索与推理引擎

### 4.1 核心架构

Vespa 采用**容器/内容/配置**三集群架构：

```
┌───────────────────────────────────────────────────────────────┐
│                        Vespa Cluster                          │
│                                                               │
│  ┌─────────────────────────────────────────────────────────┐ │
│  │               Container Cluster (无状态)                │ │
│  │                                                         │ │
│  │  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐  │ │
│  │  │  Container   │  │  Container   │  │  Container   │  │ │
│  │  │  Node 1      │  │  Node 2      │  │  Node 3      │  │ │
│  │  │              │  │              │  │              │  │ │
│  │  │ ┌──────────┐ │  │ ┌──────────┐ │  │ ┌──────────┐ │  │ │
│  │  │ │Query API │ │  │ │Query API │ │  │ │Query API │ │  │ │
│  │  │ │(REST)    │ │  │ │(REST)    │ │  │ │(REST)    │ │  │ │
│  │  │ ├──────────┤ │  │ ├──────────┤ │  │ ├──────────┤ │  │ │
│  │  │ │Doc Proc  │ │  │ │Doc Proc  │ │  │ │Doc Proc  │ │  │ │
│  │  │ ├──────────┤ │  │ ├──────────┤ │  │ ├──────────┤ │  │ │
│  │  │ │Component│ │  │ │Component│ │  │ │Component│ │  │ │
│  │  │ └──────────┘ │  │ └──────────┘ │  │ └──────────┘ │  │ │
│  │  └──────────────┘  └──────────────┘  └──────────────┘  │ │
│  └──────────────────────────────┬──────────────────────────┘ │
│                                 │                             │
│  ┌──────────────────────────────┴──────────────────────────┐ │
│  │              Content Cluster (有状态)                    │ │
│  │                                                        │ │
│  │  ┌──────────────┐  ┌──────────────┐                   │ │
│  │  │  Content     │  │  Content     │  ...               │ │
│  │  │  Node 1      │  │  Node 2     │                    │ │
│  │  │              │  │              │                    │ │
│  │  │ ┌──────────┐ │  │ ┌──────────┐ │                    │ │
│  │  │ │Document  │ │  │ │Document  │ │                    │ │
│  │  │ │Store     │ │  │ │Store     │ │                    │ │
│  │  │ │(Proton)  │ │  │ │(Proton)  │ │                    │ │
│  │  │ ├──────────┤ │  │ ├──────────┤ │                    │ │
│  │  │ │Index     │ │  │ │Index     │ │                    │ │
│  │  │ │Engine    │ │  │ │Engine    │ │                    │ │
│  │  │ │(HNSW +   │ │  │ │(HNSW +   │ │                    │ │
│  │  │ │ Inverted)│ │  │ │ Inverted)│ │                    │ │
│  │  │ └──────────┘ │  │ └──────────┘ │                    │ │
│  │  └──────────────┘  └──────────────┘                   │ │
│  └────────────────────────────────────────────────────────┘ │
│                                                             │
│  ┌────────────────────────────────────────────────────────┐ │
│  │              Config Cluster (配置管理)                  │ │
│  │                                                        │ │
│  │  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐ │ │
│  │  │  Config      │  │  Config      │  │  Config      │ │ │
│  │  │  Server 1    │  │  Server 2    │  │  Server 3    │ │ │
│  │  │  (ZooKeeper) │  │  (ZooKeeper) │  │  (ZooKeeper) │ │ │
│  │  └──────────────┘  └──────────────┘  └──────────────┘ │ │
│  └────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────┘
```

**三集群详解：**

| 集群 | 组件 | 职责 |
|------|------|------|
| **Container Cluster** | Container Node | 请求处理、Query Processing、Document Processing、自定义组件 |
| **Content Cluster** | Content Node (Proton) | 数据存储、索引构建、搜索执行、排序计算 |
| **Config Cluster** | Config Server (ZooKeeper) | 配置管理、服务发现、集群协调 |

**Proton 引擎（核心存储与搜索）：**

```
┌───────────────────────────────────────┐
│              Proton                    │
│                                       │
│  ┌─────────────────────────────────┐ │
│  │        Document Store            │ │
│  │  (Memory + Disk + Attribute)    │ │
│  └──────────────┬──────────────────┘ │
│                 │                      │
│  ┌──────────────┴──────────────────┐ │
│  │         Index Engine            │ │
│  │                                 │ │
│  │  ┌──────────┐  ┌──────────┐    │ │
│  │  │Inverted  │  │HNSW      │    │ │
│  │  │Index     │  │Index     │    │ │
│  │  │(BM25)    │  │(Dense    │    │ │
│  │  │          │  │Vector)   │    │ │
│  │  └──────────┘  └──────────┘    │ │
│  │                                 │ │
│  │  ┌──────────┐  ┌──────────┐    │ │
│  │  │Attribute │  │Summary   │    │ │
│  │  │Index     │  │Fields    │    │ │
│  │  └──────────┘  └──────────┘    │ │
│  └─────────────────────────────────┘ │
│                                       │
│  ┌─────────────────────────────────┐ │
│  │      Ranking Engine            │ │
│  │  match-phase → first-phase     │ │
│  │  → second-phase → global-phase │ │
│  └─────────────────────────────────┘ │
└───────────────────────────────────────┘
```

### 4.2 查询处理流水线

```
Client Request (YQL)
         │
         ▼
┌──────────────────┐
│  Container Node  │  接收 HTTP 请求
└──────┬───────────┘
       │
       ▼
┌──────────────────┐
│  Query Parsing    │  解析 YQL，构建查询树
└──────┬───────────┘
       │
       ▼
┌──────────────────┐
│  Query Routing    │  路由到 Content Nodes
└──────┬───────────┘
       │
       ▼
┌──────────────────────────────────────────────────┐
│           Content Node (Proton)                    │
│                                                    │
│  ┌────────────────────────────────────────────┐  │
│  │  Phase 1: match-phase                      │  │
│  │  选择候选文档（倒排索引 + HNSW + 过滤）    │  │
│  │  输出：候选集（可能百万级）                 │  │
│  └───────────────────┬────────────────────────┘  │
│                      ▼                            │
│  ┌────────────────────────────────────────────┐  │
│  │  Phase 2: first-phase                       │  │
│  │  对候选集做初步排序（轻量计算）             │  │
│  │  输出：Top-N（N 通常为 100~1000）           │  │
│  └───────────────────┬────────────────────────┘  │
│                      ▼                            │
│  ┌────────────────────────────────────────────┐  │
│  │  Phase 3: second-phase                      │  │
│  │  精排（重量计算，可用 ML 模型）             │  │
│  │  输出：Top-K                                │  │
│  └───────────────────┬────────────────────────┘  │
│                      ▼                            │
│  ┌────────────────────────────────────────────┐  │
│  │  Phase 4: global-phase                      │  │
│  │  跨节点全局重排（如 diversification）       │  │
│  │  输出：最终结果                             │  │
│  └────────────────────────────────────────────┘  │
└──────────────────────────────────────────────────┘
       │
       ▼
┌──────────────────┐
│  Container Node   │  结果聚合、填充 Summary Fields
└──────────────────┘
```

### 4.3 API 设计模式

Vespa 使用 **REST API + YQL 查询语言**：

**YQL（Yahoo Query Language）：**

```
// 混合搜索：BM25 + 向量 + 业务规则
select * from sources * where
  ({targetHits: 100}nearestNeighbor(embedding, query_embedding))
  and text contains "machine learning"
  and rating > 4.0
order by relevance
```

**REST API：**

```json
// 搜索请求
POST /search/
{
  "yql": "select * from sources * where ...",
  "ranking": {
    "profile": "hybrid",
    "listSize": 10
  },
  "query": "machine learning",
  "ranking.features.query(query_embedding)": [0.1, 0.2, ...]
}

// 文档写入
POST /document/v1/{namespace}/{document-type}/docid/{id}
{
  "fields": {
    "title": "Machine Learning Basics",
    "text": "...",
    "embedding": [0.1, 0.2, ...]
  }
}
```

**Ranking Profile 配置：**

```xml
<ranking-profile name="hybrid">
  <first-phase>
    expression: alpha * closeness(field, embedding) + (1 - alpha) * bm25(title) + (1 - alpha) * bm25(text) + 0.1 * attribute(rating)
  </first-phase>
</ranking-profile>
```

**设计特点：**
- YQL 是核心查询语言，统一表达文本/向量/过滤/排序
- Ranking Profile 将排序逻辑与查询分离，支持热更新
- 自定义 Ranking Expression 支持任意数学表达式
- 支持 ONNX / XGBoost / LightGBM 模型在排序阶段执行推理

### 4.4 混合搜索支持

**Vespa 的混合搜索是最灵活的：**

```
┌──────────────────────────────────────────────────────────┐
│                    YQL Query                             │
│                                                          │
│  select * from sources * where                           │
│    ({targetHits: 100}nearestNeighbor(embedding, q_emb))  │  ← 向量搜索
│    and text contains "ML"                                │  ← 全文检索
│    and category = "tech"                                 │  ← 标量过滤
│    and price < 100                                       │  ← 业务规则
│                                                          │
│  ranking profile: hybrid                                 │
│  ┌────────────────────────────────────────────────────┐ │
│  │  first-phase expression:                          │ │
│  │    0.5 * closeness(field, embedding)              │ │
│  │    + 0.3 * bm25(title)                            │ │
│  │    + 0.1 * bm25(text)                             │ │
│  │    + 0.1 * attribute(popularity)                  │ │
│  └────────────────────────────────────────────────────┘ │
│                                                          │
│  second-phase:                                           │
│  ┌────────────────────────────────────────────────────┐ │
│  │  ONNX Model Inference                             │ │
│  │  (cross-encoder reranking)                        │ │
│  └────────────────────────────────────────────────────┘ │
└──────────────────────────────────────────────────────────┘
```

**核心优势：**
- **统一查询语言**：YQL 将文本、向量、过滤、业务规则统一在一个查询中
- **灵活排序**：4 阶段排序，可在任意阶段嵌入 ML 模型
- **模型推理**：排序阶段直接执行 ONNX / XGBoost / LightGBM 模型
- **streaming search**：支持实时索引，文档写入后立即可搜

### 4.5 性能优化技术

| 技术 | 描述 |
|------|------|
| **4 阶段排序** | match → first-phase → second-phase → global-phase，逐级缩小候选集 |
| **实时索引** | 文档写入后立即可搜，无需等待索引构建 |
| **HNSW + 倒排双索引** | 向量和文本索引并行执行 |
| **ONNX 模型推理** | 排序阶段执行 ML 模型，避免额外 RPC |
| **Column Store** | Attribute 字段列存储，聚合查询高效 |
| **Proton 内存管理** | 热数据内存，冷数据磁盘，自动分层 |
| **Summary Fields** | 结果填充与搜索分离，减少 IO |
| **JVM 零 GC** | Proton 用 C++ 编写，无 GC 停顿 |

### 4.6 扩展模型

| 模式 | 说明 |
|------|------|
| **Shared-Nothing** | 每个节点独立，无共享状态 |
| **Content Node 扩展** | 按数据量水平扩展 Content Node |
| **Container Node 扩展** | 按查询 QPS 水平扩展 Container Node |
| **分片** | Document 按 hash 分到 Content Node |
| **副本** | 每个分片可配置冗余副本 |
| **Streaming Search** | 不构建索引，流式扫描，适合低频更新大数据集 |

**部署架构：**

```
┌──────────────────────────────────────────────┐
│  Container Nodes × N (无状态，水平扩展)      │
│        │              │              │        │
│        ▼              ▼              ▼        │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  │
│  │Content   │  │Content   │  │Content   │  │
│  │Node 1    │  │Node 2    │  │Node 3    │  │
│  │(Shard A) │  │(Shard B) │  │(Shard C) │  │
│  └──────────┘  └──────────┘  └──────────┘  │
│                                              │
│  ┌────────────────────────────────────────┐  │
│  │  Config Servers × 3 (ZooKeeper)       │  │
│  └────────────────────────────────────────┘  │
└──────────────────────────────────────────────┘
```

### 4.7 能力边界（Gap）

| 问题 | 说明 |
|------|------|
| **学习曲线陡峭** | YQL + Ranking Profile + Services XML 配置复杂 |
| **运维复杂** | 三集群架构，Config Server 依赖 ZooKeeper |
| **无 GraphQL** | 仅 REST API，无 GraphQL 接口 |
| **无自动向量化** | 不内置 Embedding 模型，需外部生成向量 |
| **Java 依赖** | Container Node 运行在 JVM 上 |
| **配置驱动** | Schema/Ranking 需 XML 配置文件，不够灵活 |
| **资源占用高** | 最小部署需要 3 个 Config Server + 多个 Content/Container Node |

---

## 5. Meilisearch — 开箱即用的搜索引擎

### 5.1 核心架构

Meilisearch 基于 **Rust + Milli 引擎**，追求极致的搜索体验：

```
┌──────────────────────────────────────────────────┐
│                  Meilisearch                      │
│                  (Rust Binary)                    │
│                                                   │
│  ┌──────────────────────────────────────────┐   │
│  │              API Layer                    │   │
│  │         (REST API, port 7700)            │   │
│  └───────────────────┬──────────────────────┘   │
│                      │                            │
│  ┌───────────────────┴──────────────────────┐   │
│  │           Index Manager                   │   │
│  │                                           │   │
│  │  ┌──────────────┐  ┌──────────────┐     │   │
│  │  │  Index "movies"│  │ Index "books" │    │   │
│  │  │              │  │              │     │   │
│  │  │ ┌──────────┐ │  │ ┌──────────┐ │     │   │
│  │  │ │  Milli   │ │  │ │  Milli   │ │     │   │
│  │  │ │  Engine  │ │  │ │  Engine  │ │     │   │
│  │  │ └──────────┘ │  │ └──────────┘ │     │   │
│  │  └──────────────┘  └──────────────┘     │   │
│  └──────────────────────────────────────────┘   │
│                                                   │
│  ┌──────────────────────────────────────────┐   │
│  │           Milli Engine                    │   │
│  │                                           │   │
│  │  ┌────────────────────────────────────┐  │   │
│  │  │  Indexing Pipeline                 │  │   │
│  │  │  (FST + Tokenizer + Arroy/Hannoy)  │  │   │
│  │  └────────────────────────────────────┘  │   │
│  │                                           │   │
│  │  ┌────────────────────────────────────┐  │   │
│  │  │  Query Pipeline                    │  │   │
│  │  │  (Bucket Sort Ranking)             │  │   │
│  │  └────────────────────────────────────┘  │   │
│  │                                           │   │
│  │  ┌────────────────────────────────────┐  │   │
│  │  │  Storage (LMDB / HEED)             │  │   │
│  │  └────────────────────────────────────┘  │   │
│  └──────────────────────────────────────────┘   │
│                                                   │
│  ┌──────────────────────────────────────────┐   │
│  │         Embedder Modules                  │   │
│  │  (OpenAI / HuggingFace / Ollama / REST)  │   │
│  └──────────────────────────────────────────┘   │
└──────────────────────────────────────────────────┘
```

**Milli 引擎核心组件：**

| 组件 | 职责 |
|------|------|
| **FST (Finite State Transducer)** | 前缀索引，支持模糊匹配和 typo 容错 |
| **Tokenizer** | 分词器，支持多语言 |
| **Arroy / Hannoy** | 向量索引后端（HNSW 变体），支持近似向量搜索 |
| **LMDB (HEED)** | 键值存储引擎，内存映射，零拷贝读取 |
| **BBQueue** | 无锁环形缓冲区，多线程索引构建通信 |

### 5.2 查询处理流水线

**Bucket Sort 排序管道（Meilisearch 的核心创新）：**

```
Client Query: "machien lerning"  (含 typo)
         │
         ▼
┌──────────────────┐
│  Tokenization    │  分词 → ["machien", "lerning"]
└──────┬───────────┘
       │
       ▼
┌──────────────────┐
│  FST Lookup      │  模糊匹配 → 修正为 ["machine", "learning"]
└──────┬───────────┘
       │
       ▼
┌──────────────────────────────────────────────────────┐
│           Bucket Sort Ranking Pipeline                │
│                                                       │
│  Rule 1: words        → 按"查询词命中数"分桶         │
│  ┌──────────────────────────────────────────┐        │
│  │  Bucket A: 2 words matched (最高优先)   │        │
│  │  Bucket B: 1 word matched               │        │
│  │  Bucket C: 0 words matched              │        │
│  └──────────────────────────────────────────┘        │
│       │                                               │
│       ▼ (Bucket A 内部排序)                           │
│  Rule 2: typo         → 按"typo 等级"分桶            │
│  ┌──────────────────────────────────────────┐        │
│  │  Bucket A1: 0 typo (exact match)        │        │
│  │  Bucket A2: 1 typo                      │        │
│  │  Bucket A3: 2 typos                     │        │
│  └──────────────────────────────────────────┘        │
│       │                                               │
│       ▼ (Bucket A1 内部排序)                         │
│  Rule 3: proximity    → 按"查询词间距"分桶           │
│  Rule 4: attribute   → 按"属性重要性"分桶           │
│  Rule 5: sort        → 按用户指定排序规则分桶        │
│  Rule 6: exactness   → 按"精确匹配度"分桶           │
│                                                       │
│  最终结果：按桶优先级输出 Top-K                       │
└──────────────────────────────────────────────────────┘
       │
       ▼
┌──────────────────┐
│  Format & Return │
└──────────────────┘
```

**6 条排序规则（按优先级）：**

| 规则 | 说明 | 效果 |
|------|------|------|
| **words** | 命中查询词数量 | 命中更多词的文档排在前面 |
| **typo** | typo 等级 | 精确匹配 > 1 个 typo > 2 个 typo |
| **proximity** | 查询词间距 | 词越近排序越高 |
| **attribute** | 属性重要性 | 在 title 中匹配 > 在 content 中匹配 |
| **sort** | 用户排序 | 用户指定的排序规则 |
| **exactness** | 精确匹配度 | 精确匹配 > 前缀匹配 > typo |

### 5.3 API 设计模式

Meilisearch 提供 **REST API**（唯一接口）：

```json
// 创建 Index
POST /indexes
{ "uid": "movies", "primaryKey": "id" }

// 配置排序规则
POST /indexes/movies/settings/ranking-rules
["words", "typo", "proximity", "attribute", "sort", "exactness"]

// 混合搜索
POST /indexes/movies/search
{
  "q": "machine learning",
  "hybrid": {
    "semanticRatio": 0.7
  },
  "vector": [0.1, 0.2, ...],
  "filter": "rating > 4.0",
  "sort": ["rating:desc"],
  "attributesToHighlight": ["title"],
  "hitsPerPage": 20
}

// 配置 Embedder
POST /indexes/movies/settings/embedders
{
  "default": {
    "source": "openAi",
    "model": "text-embedding-3-small",
    "apiKey": "...",
    "documentTemplate": "{{doc.title}}: {{doc.overview}}"
  }
}
```

**设计特点：**
- API 极简，开箱即用，默认配置即可获得良好搜索体验
- `/search` 端点统一处理文本/向量/混合搜索
- `hybrid.semanticRatio` 参数控制语义搜索权重
- Settings API 细粒度配置（ranking-rules / filterable-attributes / sortable-attributes）
- 支持 multi-search（一次请求搜索多个 Index）

### 5.4 混合搜索支持

```
┌─────────────────────────────────────────────────────┐
│            Meilisearch Hybrid Search                │
│                                                     │
│  POST /indexes/movies/search                       │
│  { "q": "machine learning",                        │
│    "hybrid": { "semanticRatio": 0.7 } }            │
│                                                     │
│          ┌──────────────┐   ┌──────────────┐       │
│          │  BM25 Branch │   │ Vector Branch│       │
│          │  (Inverted   │   │ (Arroy/Hannoy│       │
│          │   Index)     │   │  HNSW)       │       │
│          └──────┬───────┘   └──────┬───────┘       │
│                 │                  │                 │
│                 ▼                  ▼                 │
│          ┌──────────────────────────────────┐       │
│          │   Semantic Ratio Fusion          │       │
│          │   0.7 * vector + 0.3 * bm25     │       │
│          │   (configurable)                 │       │
│          └──────────────────────────────────┘       │
│                                                     │
│          ┌──────────────────────────────────┐       │
│          │   Bucket Sort Re-ranking          │       │
│          │   (words→typo→proximity→...)      │       │
│          └──────────────────────────────────┘       │
└─────────────────────────────────────────────────────┘
```

- **Embedder 支持**：OpenAI / HuggingFace / Ollama / REST API / userProvided
- **自动向量化**：配置 Embedder 后，文档写入时自动生成向量
- **documentTemplate**：定义从文档字段到向量化文本的模板
- **semanticRatio**：0 = 纯 BM25，1 = 纯向量，0.5 = 混合

### 5.5 性能优化技术

| 技术 | 描述 |
|------|------|
| **LMDB (HEED)** | 内存映射键值存储，零拷贝读取，无序列化开销 |
| **Bucket Sort** | 无需全局排序，按规则逐级分桶，O(n) 复杂度 |
| **FST 索引** | 有限状态转换器，前缀查询和模糊匹配高效 |
| **BBQueue** | 无锁环形缓冲区，索引构建线程零等待通信 |
| **多线程提取** | 文档提取并行化，充分利用多核 |
| **增量索引** | 文档写入后立即可搜（< 1s） |
| **Lazy Decoding** | 存储层延迟解码，减少不必要的数据处理 |
| **Arroy 向量索引** | HNSW 变体，LMDB 上构建，内存映射 |

**<50ms p99 的关键：**
1. LMDB 内存映射 → 零拷贝读取
2. Bucket Sort → 避免全局排序
3. FST → O(1) 前缀查找
4. Rust 零成本抽象 → 无 GC 停顿
5. 增量索引 → 无需等待索引构建

### 5.6 扩展模型

| 模式 | 说明 |
|------|------|
| **单节点** | 默认模式，一个二进制 |
| **Meilisearch Cloud** | 官方云服务，支持高可用 |
| **分片** | 不支持原生分片，需应用层实现 |
| **副本** | Cloud 模式支持副本 |

**限制：** Meilisearch 设计上偏单机，分布式能力较弱。大数据集需依赖 Meilisearch Cloud 或外部分片。

### 5.7 能力边界（Gap）

| 问题 | 说明 |
|------|------|
| **不支持分布式** | 无原生分片，单机数据量受限于内存 |
| **无 gRPC** | 仅 REST API，高性能场景受限 |
| **向量能力有限** | Arroy/Hannoy 不如专用向量数据库成熟 |
| **无复杂过滤** | filterable-attributes 需预声明，过滤能力不如 ES |
| **无聚合** | 不支持 Facet 以外的聚合 |
| **不支持 JOIN** | 跨 Index 无关联查询 |
| **大数据集性能** | 单机 LMDB 受内存限制，超过内存后性能下降 |
| **无自定义排序表达式** | 仅支持预定义的 6 条排序规则，无法编写 Vespa 风格的自定义表达式 |

---

## 6. Nixiesearch — 无状态云原生搜索

### 6.1 核心架构

Nixiesearch 的核心理念是 **Lucene over S3 + 无状态计算**：

```
┌───────────────────────────────────────────────────────────┐
│                      Nixiesearch                           │
│                                                            │
│  ┌──────────────────────────────────────────────────┐     │
│  │              API Layer (REST)                     │     │
│  └───────────────────┬──────────────────────────────┘     │
│                      │                                      │
│  ┌───────────────────┴──────────────────────────────┐     │
│  │           Search Core (Lucene)                   │     │
│  │                                                  │     │
│  │  ┌──────────────┐  ┌──────────────────────────┐ │     │
│  │  │  Lucene      │  │  Embedding Inference     │ │     │
│  │  │  Index       │  │  (ONNX / OpenAI / Cohere)│ │     │
│  │  │  (on S3)     │  │                          │ │     │
│  │  └──────────────┘  └──────────────────────────┘ │     │
│  │                                                  │     │
│  │  ┌──────────────┐  ┌──────────────────────────┐ │     │
│  │  │  LLM RAG    │  │  Index Manager           │ │     │
│  │  │  (LlamaCPP) │  │  (Pull-based)            │ │     │
│  │  └──────────────┘  └──────────────────────────┘ │     │
│  └──────────────────────────────────────────────────┘     │
│                                                            │
│  ┌──────────────────────────────────────────────────┐     │
│  │           Storage Layer                          │     │
│  │  ┌──────────┐  ┌──────────┐  ┌──────────────┐  │     │
│  │  │  S3      │  │  Local   │  │  Kafka/S3    │  │     │
│  │  │  (Remote)│  │  (Cache) │  │  (Source)     │  │     │
│  │  └──────────┘  └──────────┘  └──────────────┘  │     │
│  └──────────────────────────────────────────────────┘     │
│                                                            │
│  ┌──────────────────────────────────────────────────┐     │
│  │           Config (Immutable YAML)                │     │
│  │  schema:                                         │     │
│  │    index:                                        │     │
│  │      docs:                                       │     │
│  │        fields:                                   │     │
│  │          title: { type: text, search: true }      │     │
│  │          body: { type: text, search: true }      │     │
│  │          embedding: { type: vector, dimension: 768 }│   │
│  │        embed:                                    │     │
│  │          using: onnx-e5                          │     │
│  └──────────────────────────────────────────────────┘     │
└───────────────────────────────────────────────────────────┘
```

**核心设计理念：**

| 理念 | 说明 |
|------|------|
| **Lucene over S3** | 索引存储在 S3，搜索时下载到本地缓存 |
| **无状态计算** | 搜索节点无持久状态，可随时启停 |
| **Pull-based 索引** | 从 Kafka/S3/文件拉取数据构建索引，非推模式 |
| **不可变配置** | Schema 和索引配置通过 YAML 文件声明，不可运行时修改 |
| **内置 Embedding** | 支持 ONNX 模型本地推理，无需外部 API |
| **内置 RAG** | LlamaCPP 集成，搜索结果可直接送入 LLM 生成回答 |

### 6.2 查询处理流水线

```
Client Request (REST)
         │
         ▼
┌──────────────────┐
│  API Layer       │  解析请求
└──────┬───────────┘
       │
       ▼
┌─────────────────────────────────────────────┐
│  Index Loading (Lazy)                       │
│                                              │
│  ┌─────────────────────────────────────┐   │
│  │  Check Local Cache                  │   │
│  │  If miss → Download from S3         │   │
│  │  → Warm up Lucene Reader            │   │
│  └─────────────────────────────────────┘   │
└──────┬──────────────────────────────────────┘
       │
       ▼
┌─────────────────────────────────────────────┐
│  Search Execution                            │
│                                              │
│  ┌────────────────────────────────────┐     │
│  │  If semantic search:              │     │
│  │  ① Embedding Inference            │     │
│  │     (ONNX model / OpenAI API)     │     │
│  │  ② Lucene Vector Search (HNSW)    │     │
│  └────────────────────────────────────┘     │
│                                              │
│  ┌────────────────────────────────────┐     │
│  │  If full-text search:              │     │
│  │  ① Lucene BM25 Search             │     │
│  └────────────────────────────────────┘     │
│                                              │
│  ┌────────────────────────────────────┐     │
│  │  If hybrid search:                 │     │
│  │  ① BM25 + Vector parallel         │     │
│  │  ② RRF Fusion                     │     │
│  └────────────────────────────────────┘     │
│                                              │
│  ┌────────────────────────────────────┐     │
│  │  If RAG:                           │     │
│  │  ① Search results                 │     │
│  │  ② LlamaCPP inference             │     │
│  │  ③ Generated answer               │     │
│  └────────────────────────────────────┘     │
└─────────────────────────────────────────────┘
       │
       ▼
┌──────────────────┐
│  Response        │
└──────────────────┘
```

### 6.3 API 设计模式

Nixiesearch 提供 **REST API**：

```json
// 搜索
POST /v1/index/{index}/search
{
  "query": "machine learning",
  "fields": ["title", "body"],
  "limit": 10,
  "filter": { "eq": { "category": "tech" } }
}

// 语义搜索
POST /v1/index/{index}/search
{
  "query": "machine learning",
  "semantic": true
}

// RAG 搜索
POST /v1/index/{index}/search
{
  "query": "What is machine learning?",
  "rag": {
    "prompt": "Answer based on: {context}"
  }
}

// 文档写入
POST /v1/index/{index}/ingest
{
  "doc": {
    "title": "Machine Learning Basics",
    "body": "..."
  }
  // 向量由内置 Embedder 自动生成
}
```

**设计特点：**
- API 极简，三个核心端点：search / ingest / (管理通过 YAML 配置)
- `semantic: true` 一键开启语义搜索
- `rag` 参数直接在搜索请求中启用 RAG
- 不可变配置：Schema 通过 YAML 文件声明，不支持运行时动态修改

### 6.4 混合搜索支持

```
┌──────────────────────────────────────────────┐
│          Nixiesearch Hybrid Search           │
│                                              │
│  query: "machine learning"                   │
│  semantic: true                              │
│                                              │
│  ┌────────────┐    ┌────────────────────┐   │
│  │ BM25       │    │ Semantic Search    │   │
│  │ (Lucene    │    │ (ONNX embed +     │   │
│  │  inverted) │    │  Lucene HNSW)     │   │
│  └─────┬──────┘    └─────────┬────────┘   │
│        │                     │              │
│        ▼                     ▼              │
│  ┌─────────────────────────────────────┐   │
│  │         RRF Fusion                  │   │
│  └─────────────────────────────────────┘   │
└──────────────────────────────────────────────┘
```

- **内置 Embedding 推理**：ONNX 模型本地推理（如 e5-small），无外部 API 调用
- **OpenAI / Cohere**：也支持调用外部 API 生成向量
- **RRF 融合**：BM25 + 向量搜索通过 Reciprocal Rank Fusion 合并
- **内置 RAG**：LlamaCPP 在本地运行 LLM，搜索结果自动送入生成回答

### 6.5 性能优化技术

| 技术 | 描述 |
|------|------|
| **S3 索引缓存** | Lucene 索引从 S3 下载到本地缓存，避免重复下载 |
| **ONNX 推理** | 本地 Embedding 推理，无网络延迟 |
| **LlamaCPP** | 本地 LLM 推理，RAG 无需外部 API |
| **Lucene 成熟索引** | 复用 Apache Lucene 的优化（倒排索引、HNSW、Codec 优化） |
| **蓝绿部署** | 新索引构建完成后原子切换，零停机 |
| **不可变索引** | 索引一旦构建即不可变，查询无需加锁 |
| **Pull-based** | 索引构建与搜索解耦，不影响搜索性能 |

### 6.6 扩展模型

```
┌───────────────────────────────────────────────────────────┐
│                    Nixiesearch Deployment                 │
│                                                           │
│  ┌──────────────────────────────────────────────────┐    │
│  │              Search Nodes (无状态)                │    │
│  │                                                   │    │
│  │  ┌──────────┐  ┌──────────┐  ┌──────────┐      │    │
│  │  │ Search   │  │ Search   │  │ Search   │      │    │
│  │  │ Node 1   │  │ Node 2   │  │ Node 3   │      │    │
│  │  │ (cache   │  │ (cache   │  │ (cache   │      │    │
│  │  │  S3 idx) │  │  S3 idx) │  │  S3 idx) │      │    │
│  │  └──────────┘  └──────────┘  └──────────┘      │    │
│  └──────────────────────────────────────────────────┘    │
│                                                           │
│  ┌──────────────────────────────────────────────────┐    │
│  │              Index Builder (离线)                 │    │
│  │                                                   │    │
│  │  Kafka/S3/Files ──▶ Pull ──▶ Build Lucene Index  │    │
│  │                              ──▶ Push to S3      │    │
│  └──────────────────────────────────────────────────┘    │
│                                                           │
│  ┌──────────────────────────────────────────────────┐    │
│  │              S3 Bucket (索引存储)                 │    │
│  └──────────────────────────────────────────────────┘    │
└───────────────────────────────────────────────────────────┘
```

**扩展特点：**
- **搜索节点无状态**：可随时启停，Kubernetes 原生
- **蓝绿部署**：新索引版本推送至 S3，搜索节点切换缓存
- **无分片**：设计上不支持分片，单索引必须完整加载到一个节点
- **水平扩展受限**：通过增加搜索节点扩展读能力，但单索引无法拆分

### 6.7 能力边界（Gap）

| 问题 | 说明 |
|------|------|
| **不支持分片** | 单索引必须完整加载到一个节点，数据量受限于节点内存/磁盘 |
| **不可变配置** | Schema 变更需重建索引，不支持运行时动态修改 |
| **Pull-based 延迟** | 索引更新延迟取决于 Pull 间隔，非实时 |
| **项目早期** | 相比其他产品，社区小，功能不完善 |
| **无 gRPC** | 仅 REST API |
| **过滤能力有限** | 基础的 eq/gt/lt/range 过滤，不如 Vespa/ES 灵活 |
| **无聚合** | 不支持 Facet/聚合 |
| **S3 依赖** | 索引存储强依赖 S3，本地部署需 MinIO 等替代 |
| **冷启动延迟** | 首次查询需从 S3 下载索引，延迟较高 |

---

## 7. 综合对比分析

### 7.1 架构对比

| 维度 | Milvus | Qdrant | Weaviate | Vespa | Meilisearch | Nixiesearch |
|------|--------|--------|----------|-------|-------------|-------------|
| **语言** | Go + C++ | Rust | Go | Java + C++ | Rust | Scala + Lucene |
| **架构风格** | 存算分离 4 层 | 单二进制 | Go + 模块 | 三集群 | 单二进制 | 无状态 + S3 |
| **存储引擎** | MinIO/S3 | RocksDB | LSM-Tree | Proton | LMDB (HEED) | Lucene on S3 |
| **WAL** | Pulsar/Kafka | 内置 WAL | 内置 WAL | 内置 | 无 | 无（Pull-based） |
| **元数据** | etcd | 本地 | 本地 | ZooKeeper | 本地 | YAML 配置 |
| **核心索引** | HNSW/IVF/DiskANN | HNSW | HNSW + BQ | HNSW + 倒排 | FST + Arroy | Lucene 倒排 + HNSW |
| **部署复杂度** | 高 | 低 | 中 | 高 | 低 | 中 |

### 7.2 查询处理对比

| 维度 | Milvus | Qdrant | Weaviate | Vespa | Meilisearch | Nixiesearch |
|------|--------|--------|----------|-------|-------------|-------------|
| **查询模型** | MPP（Map→Reduce） | 单阶段过滤 | 双路并行 + RRF | 4 阶段排序 | Bucket Sort | 双路 + RRF |
| **过滤策略** | 先搜后滤 | 遍历时同步过滤 | 先搜后滤 | 匹配阶段过滤 | Bucket 内过滤 | Lucene 过滤 |
| **排序能力** | 距离排序 | 距离 + Payload 排序 | alpha 加权 | 自定义表达式 | 6 条规则管道 | BM25 + 向量融合 |
| **实时搜索** | Growing Segment | 支持 | 支持 | 支持 | 增量索引 | Pull-based 有延迟 |
| **聚合能力** | 无 | 无 | 无 | Column Store 聚合 | Facet 仅统计 | 无 |
| **自定义排序** | Ranker 融合 | 无 | alpha 加权 | 完全自定义表达式 | 6 条固定规则 | 无 |

### 7.3 API 设计对比

| 维度 | Milvus | Qdrant | Weaviate | Vespa | Meilisearch | Nixiesearch |
|------|--------|--------|----------|-------|-------------|-------------|
| **REST** | 无（第三方） | 有 (6333) | 有 | 有 | 有 (7700) | 有 |
| **gRPC** | 有 | 有 (6334) | 有 (v1.19+) | 无 | 无 | 无 |
| **GraphQL** | 无 | 无 | 有 | 无 | 无 | 无 |
| **查询语言** | 无 | filter 表达式 | GraphQL hybrid | YQL | JSON DSL | JSON DSL |
| **SDK 语言** | Python/Go/Java/Node | Python/Go/JS/RS | Python/Go/JS/Java | Python/Java | Python/JS/PHP/Rust | - |
| **API 风格** | Schema-First gRPC | REST-First | GraphQL-First | Config-First | REST-First | Config-First |

### 7.4 混合搜索对比

| 维度 | Milvus | Qdrant | Weaviate | Vespa | Meilisearch | Nixiesearch |
|------|--------|--------|----------|-------|-------------|-------------|
| **BM25** | 稀疏向量间接支持 | 稀疏向量 + 全文索引 | 原生 BM25 | 原生 BM25 | 原生 BM25 | Lucene BM25 |
| **向量搜索** | HNSW/IVF/DiskANN | HNSW | HNSW + BQ | HNSW | Arroy/Hannoy | Lucene HNSW |
| **融合算法** | Weighted / RRF | RRF / DBSF | RRF (alpha) | 自定义表达式 | semanticRatio | RRF |
| **自动向量化** | 无 | 无 | 有（text2vec-*） | 无 | 有（OpenAI/HF/Ollama） | 有（ONNX/OpenAI/Cohere） |
| **内置 RAG** | 无 | 无 | 有（generate） | 无 | 无 | 有（LlamaCPP） |
| **灵活度** | 中 | 中 | 中 | 最高 | 低 | 低 |

### 7.5 性能优化对比

| 技术 | Milvus | Qdrant | Weaviate | Vespa | Meilisearch | Nixiesearch |
|------|--------|--------|----------|-------|-------------|-------------|
| **向量量化** | PQ (IVF_PQ) | Scalar/PQ/Binary | Binary Quantization | 无 | 无 | 无 |
| **磁盘索引** | DiskANN | mmap | 无 | Column Store | LMDB mmap | S3 + 缓存 |
| **GPU 加速** | 有（Knowhere GPU） | 无 | 无 | 无 | 无 | 无 |
| **过滤优化** | 先搜后滤 | 遍历时同步过滤 | 先搜后滤 | 匹配阶段 | Bucket Sort | Lucene |
| **内存管理** | Segment 热加载 | mmap + 量化 | 全内存 | 分层存储 | LMDB mmap | S3 缓存 |
| **零拷贝** | 无 | mmap | 无 | 无 | LMDB mmap | 无 |
| **无锁设计** | 无 | 部分无锁 | 无 | 无 | BBQueue | 无 |

### 7.6 扩展模型对比

| 维度 | Milvus | Qdrant | Weaviate | Vespa | Meilisearch | Nixiesearch |
|------|--------|--------|----------|-------|-------------|-------------|
| **分布式** | 原生支持 | Engineering Preview | 支持 | 原生支持 | 不支持 | 支持（有限） |
| **分片** | 自动分片 | 手动分片 | 自动分片 | 自动分片 | 不支持 | **不支持** |
| **副本** | 支持 | 支持 | 支持 | 支持 | Cloud 支持 | 多节点缓存 |
| **多租户** | 无 | 无 | Bucket 级 | Grouping | 无 | 无 |
| **K8s 原生** | 是（Operator） | 否 | 否 | 是 | 否 | 是 |
| **存算分离** | 是 | 否 | 否 | 否 | 否 | 是 |
| **水平扩展** | 优秀 | 一般 | 良好 | 优秀 | 不支持 | 读扩展 |
| **最小部署** | Standalone 单二进制 | 单二进制 | 单二进制 | 3 集群 | 单二进制 | 单二进制 + S3 |

### 7.7 能力边界总结

| 产品 | 核心优势 | 关键 Gap |
|------|----------|----------|
| **Milvus** | 云原生、存算分离、GPU 加速、10 亿级数据 | 全文弱、无内置 Embedding、运维复杂、无聚合 |
| **Qdrant** | 性能极佳、过滤优化、量化丰富、API 双协议 | 分布式不成熟、无内置 Embedding、单机内存限制 |
| **Weaviate** | 自动向量化、GraphQL、多租户、内置 RAG | 标量过滤弱、无聚合、HNSW 全内存、GraphQL 学习曲线 |
| **Vespa** | 排序最灵活、模型推理、实时索引、全栈 | 学习曲线最陡、运维最复杂、无自动向量化、无 GraphQL |
| **Meilisearch** | 开箱即用、<50ms p99、Typo 容错、API 极简 | 不支持分布式、向量能力有限、无自定义排序、大数据受限 |
| **Nixiesearch** | 无状态、内置 Embedding+RAG、零运维 | 不支持分片、项目早期、Pull-based 有延迟、过滤有限 |

### 7.8 选型建议

```
                        你需要什么？
                             │
              ┌──────────────┼──────────────┐
              ▼              ▼              ▼
         纯向量搜索      混合搜索       全栈搜索
              │              │              │
       ┌──────┴──────┐    ┌──┴──┐       ┌───┴───┐
       ▼             ▼    ▼     ▼       ▼       ▼
    Milvus       Qdrant  Weaviate    Vespa   Nixiesearch
    (10亿级)     (高性能)  (自动向量化) (最灵活)  (云原生)
                                       │
                               ┌───────┴───────┐
                               ▼               ▼
                          Meilisearch       N/A
                         (开箱即用)      
```

| 场景 | 推荐 | 原因 |
|------|------|------|
| **10 亿级纯向量搜索** | Milvus | DiskANN + 存算分离 + GPU 加速 |
| **高性能 + 精确过滤** | Qdrant | Payload-aware HNSW + 量化 |
| **快速原型 + 自动向量化** | Weaviate | text2vec 模块 + GraphQL |
| **复杂排序 + ML 模型** | Vespa | 4 阶段排序 + ONNX 推理 |
| **用户搜索 + 开箱即用** | Meilisearch | <50ms p99 + Typo 容错 |
| **K8s 原生 + 零运维** | Nixiesearch | 无状态 + S3 + 内置 Embedding/RAG |
| **SaaS 多租户** | Weaviate | Bucket 级多租户隔离 |
| **电商搜索 + 业务规则** | Vespa | YQL + 自定义排序表达式 |
| **嵌入式搜索** | Meilisearch | 单二进制 + LMDB |
| **RAG 应用** | Weaviate / Nixiesearch | 内置向量化 + RAG |

---

## 附录：术语表

| 术语 | 全称 | 含义 |
|------|------|------|
| HNSW | Hierarchical Navigable Small World | 层次可导航小世界图，近似最近邻搜索索引 |
| IVF | Inverted File Index | 倒排文件索引，先聚类再搜索 |
| PQ | Product Quantization | 乘积量化，向量压缩技术 |
| RRF | Reciprocal Rank Fusion | 倒数排名融合，多路搜索结果合并 |
| BM25 | Best Matching 25 | 经典文本相关性评分算法 |
| LSM-Tree | Log-Structured Merge-Tree | 日志结构合并树，写入优化存储结构 |
| FST | Finite State Transducer | 有限状态转换器，前缀匹配和模糊查找 |
| LMDB | Lightning Memory-Mapped Database | 内存映射键值存储 |
| WAL | Write-Ahead Log | 写前日志，保障数据持久性 |
| MPP | Massively Parallel Processing | 大规模并行处理 |
| BQ | Binary Quantization | 二值量化，32x 向量压缩 |
| mmap | Memory-Mapped File | 内存映射文件，零拷贝读取 |
| ONNX | Open Neural Network Exchange | 开放神经网络交换格式 |
| YQL | Yahoo Query Language | Vespa 的查询语言 |
