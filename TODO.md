# Vela TODO

> 最后更新：2026-06-16（测试大幅补充后）

---

## ✅ 已完成

### M0.1 协议定义
- 5 个 proto 文件 + MCP tool schema + Skill YAML

### M0.2 知识编译
- IngestPass：归一化、去重、校验
- EnrichPass：LLM 实体/关系提取 + 置信度过滤 + 冲突解决（merge/flag/keep_both）
- IndexPass：Indexer + GraphUpdater 依赖注入，回写编译产物到存储 + 实体图
- LLMClient 实现：OpenAI-compatible Chat + CompileLLMClient 适配层

### M0.3 实体图谱
- 内存 Graph：AddEntity / AddRelation / GetEntity / QueryEntities / Neighbors / DeleteEntity / DeleteRelation
- SQLite 持久化：Save / Load / HydrateGraph（含 Properties + Aliases 序列化）
- 启动时 HydrateGraph 集成（EntityGraph.Persist=true 时自动恢复）

### M0.4 检索适配
- Memory Adapter：BM25（子串匹配）+ kNN（余弦相似度）+ hybrid（RRF 融合）
- ES Adapter：真 BM25 + kNN + hybrid RRF（Retriever API），零外部依赖，纯 net/http
- Reranker：TEI / CrossEncoder / Jina 三种实现
- Embedding：OpenAI-compatible client + NoopEmbedder
- Strategy 并发执行（sync.WaitGroup）

### M0.5 服务化
- REST API：7 个端点（health/ingest/search/compile/compile-status/entities/entities-query）
- MCP Server：stdio transport + 3 tool（store/find/compile）
- Dockerfile + docker-compose.yml（含 ES + TEI reranker + TEI embedder）
- CLI：cobra + viper，Hybrid 模式（LocalClient/HTTPClient）

### 测试覆盖
- **136 测试全绿，race detector 无数据竞争**
- api: 17 | client: 22 | compile: 10 | config: 3 | embedding: 10 | entity: 15 | eval: 7 | llm: 14 | memory: 6 | search: 27 | mcp: 9
- 覆盖率：config 100% | entity 93.7% | search 90.6% | llm 89.1% | embedding 88.7% | memory 87.0% | compile 74.3% | api 73.9% | eval 77.2% | mcp 69.3% | client 49.7%
- HTTP mock server 测试覆盖：OpenAIClient、OpenAIEmbedder、CrossEncoderReranker、TEIReranker、CompileLLMClient

### 配置
- loadConfig() 使用 viper.Unmarshal，所有配置字段均生效
- mapstructure tags 补全，BindEnv 处理三层嵌套
- vela.yaml 示例 + docker-compose 环境变量

---

## 🔴 待实现

### P1 — 生产就绪
- [ ] IngestPass 分块逻辑（fixed-size chunking）
- [ ] gRPC Server 注册（当前仅有 REST）
- [ ] MCP SSE/HTTP transport
- [ ] ES Adapter 测试（需 testcontainers）
- [x] Memory Adapter 测试（6 tests: Ingest/Search/Upsert/Delete/ListDocuments/KNN/Stats）
- [ ] 异步编译 + 编译状态持久化（当前 Compile 是同步的）

### P2 — 质量提升
- [ ] 编译状态端点查询真实状态（当前 compile 是同步的，status 恒为 completed）
- [ ] API Filters 传递到 Adapter（Client.FindParams → Adapter.SearchRequest）
- [ ] 文档分块策略：fixed-size / sentence / semantic
- [ ] ES Index mapping 动态管理
