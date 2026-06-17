# Vela TODO

> 最后更新：2026-06-17（P1 全部完成 + review 修复）

---

## ✅ 已完成

### M0.1 协议定义
- 5 个 proto 文件 + MCP tool schema + Skill YAML

### M0.2 知识编译
- IngestPass：归一化、去重、校验 + fixed-size chunking + overlap（rune-based CJK 安全）
- EnrichPass：LLM 实体/关系提取 + 置信度过滤 + 冲突解决（merge/flag/keep_both）
- IndexPass：Indexer + GraphUpdater 依赖注入，回写编译产物到存储 + 实体图
- LLMClient 实现：OpenAI-compatible Chat + CompileLLMClient 适配层
- 异步编译：goroutine 后台执行 + 30min timeout + MemoryJobStore 状态追踪 + CLI 同步轮询 / --async 模式
- 编译进度反馈：ProgressFunc 回调 + Progress/Total 字段

### M0.3 实体图谱
- 内存 Graph：AddEntity / AddRelation / GetEntity / QueryEntities / Neighbors / DeleteEntity / DeleteRelation
- SQLite 持久化：Save / Load / HydrateGraph（含 Properties + Aliases 序列化）
- 启动时 HydrateGraph 集成（EntityGraph.Persist=true 时自动恢复）

### M0.4 检索适配
- Memory Adapter：BM25（子串匹配）+ kNN（余弦相似度）+ hybrid（RRF 融合）
- ES Adapter：真 BM25 + kNN + hybrid RRF（Retriever API），零外部依赖，纯 net/http
- Reranker：TEI / CrossEncoder / Jina 三种实现
- Embedding：HashEmbedder（默认，确定性零依赖）+ OpenAI-compatible client + NoopEmbedder（DEPRECATED）
- Strategy 并发执行（sync.WaitGroup）
- API Filters 全链路贯通（eq/neq/gt/gte/lt/lte/in/contains）

### M0.5 服务化
- REST API：7 个端点（health/ingest/search/compile/compile-status/entities/entities-query）
- MCP Server：stdio + SSE/HTTP 双 transport + 4 tools（store/find/compile/compile-status）+ 优雅关闭 + context timeout
- gRPC Server：4 ANRP v1 服务（Ingest/Search/Compile/Entity）+ proto 生成代码
- Dockerfile + docker-compose.yml（含 ES + TEI reranker + TEI embedder）
- CLI：cobra + viper，Hybrid 模式（LocalClient/HTTPClient）
- HTTP Server 超时保护（ReadTimeout/WriteTimeout/IdleTimeout）

### 评测
- NDCG@K / Recall@K / Precision@K / MRR 指标计算
- BEIR 数据集加载器 + go:embed 内嵌样本（15 文档 8 查询）
- vela eval 命令：--dataset / --beir-dir / --limit / --no-ingest / --output json

### 代码质量审计（37 问题全部修复）
- **Critical (4)**：io.ReadAll OOM 保护、HTTP Server 超时、HTTP 状态码检查、数组越界防御
- **High (7)**：策略/Reranker 错误可见性、viper 配置错误退出、context 传播、extractJSON 用 json.Decoder、compile 轮询超时
- **Medium (9)**：Graph 值拷贝/深拷贝、HTTPClient 超时连接池、rune 截断、strings.Join、slice 原地变异、两阶段压缩、json.Marshal 错误处理、scroll cleanup 日志、sqrt 包装清理
- **Low (6)**：ServeStdio 优雅关闭、HandleToolCall context timeout、JSON-RPC notification 检查、writeJSON 错误日志、strconv.Atoi、eval 分母修正、delete() 替代 nil

### Review 二次修复
- chunkDocument: byte→rune 切割（CJK 安全）
- Compile goroutine: 30min timeout + defer cancel + 值拷贝 params（避免闭包捕获指针）
- JSON-RPC notification: key-presence check 替代 nil check
- toolCancel: 循环中显式调用（defer 在循环中累积泄漏）
- Remove dead qrelRelMap

### 测试覆盖
- **239 测试全绿，race-free，go vet 零警告**
- api: 17 | client: 22 | compile: 17 | config: 3 | e2e: 10 | embedding: 10 | entity: 15 | eval: 20 | llm: 14 | memory: 6 | search: 27 | mcp: 16 | ES: 23 | beir: 13
- 覆盖率：config 100% | entity 91.9% | compile 91.5% | embedding 91.1% | search 89.6% | memory 87.4% | eval 81.1% | ES 80.1% | llm 80.0% | api 73.6% | mcp 66.0% | client 49.4%

### 配置
- loadConfig() 使用 viper.Unmarshal + mustBindEnv，所有配置字段均生效
- mapstructure tags 补全，BindEnv 处理三层嵌套
- vela.yaml 示例 + docker-compose 环境变量

---

## 🔴 待实现

### P2 — 质量提升
- [ ] 文档分块策略：sentence / semantic（fixed-size 已完成）
- [ ] ES Index mapping 动态管理
- [ ] gRPC Delete/GetStatus/Suggest 方法实现
- [ ] gRPC 测试

### P3 — 架构优化（审计标记，设计决策待定）
- [ ] M1: Client 接口拆分（Reader/Writer/Admin）— 大改动，需设计评审
- [ ] M13: NoopEmbedder 移除 — 向后兼容考虑，目前标记 DEPRECATED

### P4 — 未来方向
- [ ] Retriever Tree（当前 Strategy Pattern 过平）
- [ ] 多租户隔离
- [ ] 可观测性（OpenTelemetry traces/metrics）
- [ ] 持久化编译 Job Store（替代 MemoryJobStore）
- [ ] ES Adapter testcontainers 集成测试（需 Docker daemon）
