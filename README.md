# SkyTrace 航班雷达

Go 1.27、PostgreSQL/PostGIS、Leaflet。前端资源随 Go 二进制发布，地图瓦片由 CARTO 在线提供。

## 启动

安装 Docker Engine 和 Compose v2（Mac 可使用 Docker Desktop）。在项目目录执行：

```sh
cp -n .env.example .env
# 编辑 .env 设置 POSTGRES_PASSWORD，可选填 AIRPLANES_API_KEY
docker compose up -d --build --wait
docker compose ps
```

打开 http://localhost:8080 。`TRACKER_PORT` 可修改宿主机端口。应用只绑定本机，数据库未映射宿主机端口。Compose 等待数据库就绪后启动服务，再通过 `/api/state` 检查 HTTP 和数据库读取。Apple Silicon 上数据库镜像使用 amd64 模拟。

使用 `docker compose logs -f tracker` 查看日志。执行 `docker compose down` 停止服务并保留 `flightdata` 数据卷，`down -v` 会删除数据。已有卷请沿用首次初始化的密码，修改 `.env` 无法重置数据库密码。留空时默认密码为 `tracker_local`，仅适合本地测试。

可在首次启动前创建 `.env`：

```dotenv
POSTGRES_PASSWORD=请替换为随机密码
AIRPLANES_API_KEY=
```

在 Dashboard 左下角点击「API 密钥」，可保存、更换或清除 Airplanes.live 密钥。下一轮采集生效，无需重启。界面保存的密钥优先，清除后回退到 `AIRPLANES_API_KEY`；两者都为空时只调用 adsb.lol。密钥以明文保存在 PostgreSQL，接口仅返回配置状态。请限制 Dashboard、数据库及备份的访问权限。

每个来源每 12 秒查询一次区域，追踪时另查一次呼号；请确认账户配额和数据使用条款。位置坐标和呼号会发送给已启用的数据源。

已有 PostgreSQL 时，在服务器安装 PostGIS，确保数据库账号有建表权限，预先启用 `CREATE EXTENSION postgis` 或授予相应权限，然后：

```sh
export DATABASE_URL='postgres://tracker:password@localhost:5432/tracker?sslmode=disable'
go run .
```

默认监听 `127.0.0.1:8080`，可通过 `ADDR` 修改。单实例、共享配置、无用户认证；请勿直接暴露到公网。远程访问需自行配置 HTTPS 和访问控制。

## 使用

- 默认监测香港机场周围 35 海里。点击「编辑」可定位、输入坐标或选用地图中心，范围 1–250 海里。浏览器定位和系统通知需要 localhost 或 HTTPS。
- 输入 ADS-B 广播呼号（例如 `CPA100`），可持续采集一个目标，即使它已飞出范围。暂不转换 IATA 票面航班号。区域采集始终继续。按飞机地址合并，采用最新位置，补充缺少的身份信息。超过 60 秒未更新的目标退出实时列表。
- 点击飞机查看过去 24 小时内本机采集到的航迹，间隔超过 5 分钟断线。采集前和信号覆盖外的数据无法补齐。位置和事件保留约 7 天。
- 起降记录显示最近 50 条。依据同一飞机在 90 秒内的 `alt_baro` 地面标志变化推断，信号丢失或错误可能导致漏报、误报。开启通知后请保持页面运行；追踪时只通知该呼号，否则通知监测区内的起降。浏览器挂起可能导致延迟或遗漏。仅供观测。

## GitHub Packages 镜像

`.github/workflows/container.yml` 在 PR 上执行 Go 和 PostGIS 测试。推送 `main` 后自动发布 `ghcr.io/maodijim/flighttracker:main` 和 `sha-<短提交号>`。推送版本标签（例如 `v1.2.3`）发布 `:1.2.3`，稳定版同时更新 `:latest`。预发布版本（例如 `v1.2.3-rc.1`）不会更新 `latest`。也可在 Actions → Container image 手动运行。发布使用内置 `GITHUB_TOKEN`，无需配置个人令牌。

应用镜像支持 Linux amd64 和 arm64。首次发布的 GHCR 包通常为私有，需在 Packages 设置中开放读取，或用具备 `read:packages` 的令牌登录 `docker login ghcr.io`。部署时在 `.env` 中设置 `TRACKER_IMAGE=ghcr.io/maodijim/flighttracker:main`，生产环境建议指定已发布的固定版本。执行：

```sh
docker compose up -d --pull always --no-build --wait
```

恢复本地构建时移除 `TRACKER_IMAGE` 并执行 `docker compose up -d --build --wait`。

## 测试

执行 `go test ./...` 和 `go vet ./...`。提供 `TEST_DATABASE_URL` 时额外执行起降事件 SQL 测试，建议使用独立的 PostGIS 测试库。
