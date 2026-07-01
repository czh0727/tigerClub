# TigerClub

TigerClub is a vertical community second-hand trading project design for campus-recruitment interviews and architecture learning.

The repository now contains a runnable Go microservice skeleton and local Docker infrastructure. Detailed design documents live in `docs/`.

## 本地启动

```bash
bash scripts/本地启动.sh
```

如果只想先启动中间件：

```bash
bash scripts/基础设施启动.sh
```

常用入口：

- Gateway: http://localhost:8080
- Prometheus: http://localhost:9090
- Grafana: http://localhost:3000
- Jaeger: http://localhost:16686
- MinIO Console: http://localhost:9003

更多说明见 `docs/架构落地说明.md`。
