# FlightTracker 航班雷达

[English](README.md) | 简体中文

FlightTracker 使用 Go 1.27、PostgreSQL、PostGIS 和 Leaflet。前端资源随 Go 可执行文件一起发布。两种底图均使用 OpenStreetMap 在线瓦片，深色效果由浏览器本地渲染。

![FlightTracker 展示旧金山湾区的 DAL335 航迹和附近飞机](docs/dashboard.png)

*仪表盘示例使用模拟航班数据。地图 © [OpenStreetMap 贡献者](https://www.openstreetmap.org/copyright)。*

## 快速开始

### 使用 Docker Compose 启动

安装 Docker Engine 和 Compose v2。macOS 用户可以使用 Docker Desktop。在项目目录中执行：

```sh
cp -n .env.example .env
# 编辑 .env，设置 POSTGRES_PASSWORD，可选填 AIRPLANES_API_KEY
docker compose up -d --build --wait
docker compose ps
```

打开 http://localhost:8080 。可通过 `TRACKER_PORT` 修改宿主机端口。应用只监听本机地址，数据库端口不映射到宿主机。

Compose 会等待数据库就绪后再启动应用，随后通过 `/api/state` 检查 HTTP 连接和数据库读取是否正常。在 Apple Silicon 上，数据库镜像通过 amd64 模拟运行。

- 使用 `docker compose logs -f tracker` 实时查看日志。
- 使用 `docker compose down` 停止服务并保留 `flightdata` 数据卷。**执行 `docker compose down -v` 会删除数据。**
- 使用已有数据卷时，请沿用首次初始化时设置的密码。修改 `.env` 无法重置数据库密码。密码留空时默认使用 `tracker_local`，仅适合本地测试。

### 配置数据源

首次启动前，可在 `.env` 中设置：

```dotenv
POSTGRES_PASSWORD=请替换为随机密码
AIRPLANES_API_KEY=
ADSB_LOL_API_KEY=
OPENSKY_CLIENT_ID=
OPENSKY_CLIENT_SECRET=
```

点击仪表盘左下角的「API 密钥」，即可分别保存、更换或清除 adsb.lol、Airplanes.live 和 OpenSky 凭据。系统优先使用在仪表盘中保存的凭据，清除后改用对应环境变量。均未配置时，只查询 adsb.lol。

密钥以明文保存在 PostgreSQL 中，接口仅返回是否已配置密钥。请限制对仪表盘、数据库和备份的访问。

点击「采集频率」设置各来源间隔。adsb.lol 默认无密钥 180 秒、有密钥 12 秒，Airplanes.live 默认 12 秒，OpenSky 默认 24 秒。保存当前默认值会启用自动切换，其他自定义值保持固定。升级时旧的 12 秒设置视为自动模式。180 秒间隔下单区域每天约 480 次请求，额外查询另计。超过 60 秒未更新的飞机会暂时从地图消失。浏览器仍每 12 秒刷新一次面板。

### OpenSky Network

在 [OpenSky 账户](https://opensky-network.org/my-opensky/account) 创建 OAuth 客户端，点击「API 密钥 → OpenSky」保存客户端 ID 和密钥，或配置上述环境变量。界面保存的凭据优先，清除后回退至环境变量。服务器自动续期令牌。OpenSky 接收区域边界以及区域外已知飞机的 ICAO24 地址，按区域和合并地址请求轮询。首次按呼号查询仍由原有数据源处理。

通常每个积分至少间隔 24 秒，较大区域消耗更多积分。面板显示 `X-Rate-Limit-Remaining` 返回的状态查询余额，余额较低时降低频率。遇到 HTTP 429 或余额为零时，按 `X-Rate-Limit-Retry-After-Seconds` 或 `Retry-After` 暂停；缺少重试时间时等到下一个 UTC 日。暂停状态仅保存在内存中。详见 [OpenSky 积分规则](https://openskynetwork.github.io/opensky-api/rest.html#api-credits)。

### 使用已有的 PostgreSQL 数据库

在数据库服务器上安装 PostGIS，并确保数据库账号有建表权限。在目标数据库中执行 `CREATE EXTENSION postgis`，或授予该账号相应权限。然后执行：

```sh
export DATABASE_URL='postgres://tracker:password@localhost:5432/tracker?sslmode=disable'
go run .
```

应用默认监听 `127.0.0.1:8080`，可通过 `ADDR` 修改监听地址。

**请勿将 FlightTracker 直接暴露到公网。** 应用以单实例运行，所有用户共享配置，且没有用户认证。远程访问时，请自行配置 HTTPS 和访问控制。

## 使用说明

新增追踪呼号时，系统立即单独查询一次该呼号。后续按各数据源设定的间隔更新。首次查询失败时，呼号仍保留在追踪列表中。

- **起降时间**：详情卡以设备本地时间显示 ADS-B 观测起降时间。空中飞机有可用目的地时，按直线距离和地速粗估到达时间，未考虑实际航路和等待。缺少数据时显示 `—`。ADSBDB 不提供时刻。可选在 `.env` 配置 `AEROAPI_KEY` 后重新创建容器，点击详情中的 FlightAware 查询按钮并确认，按呼号获取预计离地和着陆时间。每次查询可能计费，结果显示 5 分钟。请限制服务访问权限，避免他人使用你的配额。

服务启动时立即在后台从 OurAirports 刷新机场列表，之后每 24 小时刷新一次。校验通过的数据保存在 PostgreSQL 中。更新失败时继续使用上次成功的数据，没有缓存时使用内置机场列表。

- **查看机场附近飞机。** 在追踪框输入三字 IATA 或四字 ICAO 机场代码（例如 `HKG`、`VHHH`）。选择商业航班时，应用会把呼号发送到 ADSBDB 查询参考航线。点击机场会定位到已有区域，或用第一个区域的半径添加新区域，保留所有追踪。列表显示范围内所有飞机，包括过境飞机。机场坐标来自 [OurAirports](https://ourairports.com/data/) 的公共领域数据快照。

- **监测区域**：默认监测香港国际机场周围 35 海里。支持 1–4 个监测区域，点击「添加区域」或「编辑」即可使用当前位置、输入坐标或选用地图中心。监测半径可设为 1–250 海里。浏览器定位和系统通知需要 localhost 或 HTTPS。
- **追踪航班**：输入 ADS-B 广播呼号（如 `CPA100`），可依次添加最多 5 个呼号。点击呼号可单独跟随飞机，即使它已飞出监测区域。暂不支持转换机票上的 IATA 航班号。追踪期间仍会采集区域数据。系统按飞机地址合并报告，采用最新位置并补充缺失的身份信息。超过 60 秒未更新的飞机会退出实时列表。
- **查看航迹**：点击飞机可查看当前实例在过去 24 小时内采集的航迹。相邻位置的时间间隔超过 5 分钟时，航迹会断开。采集开始前或信号覆盖范围外的位置数据无法补齐。位置和事件保留约 7 天。
- **查看起降记录**：列表显示最近 50 条事件。系统根据同一架飞机在 90 秒内两次报告中 `alt_baro` 地面标志的变化推断起降。信号丢失或数据错误可能导致漏报或误报，记录仅供观测。
- **接收通知**：开启通知后，请保持页面运行。有追踪呼号时通知所有已追踪呼号，未追踪时通知所有监测区域内的起降事件。浏览器挂起页面可能导致通知延迟或遗漏。

## GitHub Packages 容器镜像

`.github/workflows/container.yml` 工作流会在拉取请求（PR）中运行 Go 和 PostGIS 测试，并按以下规则将镜像发布到 `ghcr.io/maodijim/flighttracker`：

- 推送到 `main` 分支：发布 `:main` 和 `:sha-<短提交号>`。
- 推送稳定版标签（如 `v1.2.3`）：发布 `:1.2.3` 并更新 `:latest`。
- 推送预发布标签（如 `v1.2.3-rc.1`）：发布 `:1.2.3-rc.1`，不更新 `:latest`。

也可在 **Actions → Container image** 中手动运行工作流。发布使用内置的 `GITHUB_TOKEN`，无需配置个人访问令牌。

应用镜像支持 Linux amd64 和 arm64。首次发布到 GitHub Container Registry（GHCR）的包通常为私有。请在包设置中授予读取权限，或使用具有 `read:packages` 权限的令牌执行 `docker login ghcr.io`。

部署已发布的镜像时，在 `.env` 中设置 `TRACKER_IMAGE=ghcr.io/maodijim/flighttracker:main`。生产环境建议指定固定的发布版本。然后执行：

```sh
docker compose up -d --pull always --no-build --wait
```

如需恢复本地构建，请从 `.env` 中移除 `TRACKER_IMAGE`，然后执行 `docker compose up -d --build --wait`。

## 测试

执行 `go test ./...` 和 `go vet ./...`。设置 `TEST_DATABASE_URL` 后，还会运行起降事件的 SQL 测试。建议使用独立的 PostGIS 测试数据库。
