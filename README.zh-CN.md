# FlightTracker 航班雷达

[English](README.md) | 简体中文

**FlightTracker** 是一款可自行部署的航班追踪工具，能将多个数据源提供的实时飞机位置汇集到同一张 OpenStreetMap 地图上。你可以按呼号追踪航班，同时监控多个机场周边的空中交通，并通过浏览器、Telegram、Slack 或 Discord 接收起降通知。

你可以搜索和回放服务器记录的飞行轨迹，也可以导入 adsb.lol 每日归档，查看更早的航班。[使用 Docker Compose 快速部署](#快速开始)后，无需 API 密钥即可使用 adsb.lol 数据。

![按飞机地址 ADB0B4 追踪旧金山湾区的 AAL491 航班](docs/dashboard.png)

选择「航班」按呼号追踪，或选择「飞机」在呼号变化后继续追踪同一架飞机。两种模式合计最多添加 5 个目标。飞机模式支持六位 ICAO 十六进制地址或注册号，系统通过 ADSBDB 将注册号解析为地址。FR24 非官方 SDK 无法获取注册号时，监控列表会显示提示，其他数据源继续按地址追踪。

实时追踪、位置预测和历史回放均使用不同图标区分飞机、直升机和气球。气球图标始终朝上。系统根据机型、ADS-B 类别和 `HBAL` 呼号（如 `HBAL846`）识别类型，无法识别时默认显示飞机图标。

### 机场起降统计

悬停在机场图标上可预览最近 24 小时的起降情况。点击或轻触图标可按小时或天自选范围，上限由事件保留期限决定。图表将所选范围均分为 24 段，按设备本地时间显示。拖动滑块查看各时段数据，「高峰」标出起降总架次最多的时段。

选择「机场」，输入至少两个字符即可按机场名称、IATA 或 ICAO 代码查看建议。展开机场弹窗中的「航班」，可按呼号、注册号或十六进制地址搜索起降记录，点击记录查看航班详情。

![旧金山国际机场起降趋势图和可搜索的航班列表](docs/airport-summary.png)

*旧金山国际机场记录截图 · 地图 © [OpenStreetMap 贡献者](https://www.openstreetmap.org/copyright)。*

统计范围为机场周边 3 公里。同一架飞机在 30 分钟内重复出现的同类事件只计一次。接收中断的时段可能显示为零。新数据库默认保留 180 天的起降事件，升级时保留原有设置。

## 天气图层

打开地图上的 **Weather（天气）** 菜单，可查看降雨雷达、地面气温和风向，以及机场 METAR 气象报告。启用 **Record weather（记录天气）** 后，系统会保存地面天气数据和雷达图像，供航班回放时查看。

![旧金山湾区深色地图上的降雨雷达、气温、风向和按颜色标记的机场气象报告](docs/weather.png)

### 机场回放

打开机场的航班列表，选择**机场回放**。这段 10 秒的循环动画展示了旧金山国际机场（SFO）周边一小时的飞行活动，降雨雷达、气温和风速随回放时间同步更新。

![旧金山国际机场周边的飞机动态与湾区降雨雷达变化](docs/airport-replay.gif)

*地图 © [OpenStreetMap 贡献者](https://www.openstreetmap.org/copyright) · 雷达：[RainViewer](https://www.rainviewer.com/) · 地面天气：[Open-Meteo](https://open-meteo.com/) · METAR：[AviationWeather.gov](https://aviationweather.gov/)。*

### 航班起降机场

航班详情优先复用 FR24 非官方 SDK 采集的航线。选中或跟随实时航班时，如果缺少近期 SDK 航线，系统可能向 FR24 发送飞机注册号补查。补查共用 SDK 的配额和冷却时间。设置 `FR24_FALLBACK=false` 可禁用 SDK 请求。航线与飞机位置冲突时，详情卡会提示，并保留人工修正。

### 导入 adsb.lol 每日归档

下载同一实例、同一天的[全部分卷](https://www.adsb.lol/docs/open-data/historical)。在「历史记录 → 导入每日归档」中选择全部分卷、合并的 `.tar` 或 gzip 压缩的 `trace_full_*.json`。可选择全部飞机、指定十六进制地址、已追踪呼号或已保存的监控区域。按开始时的设置筛选，任一采样点匹配即保存该飞机全天轨迹。进度按扫描字节数计算。可以关闭历史窗口，请保持浏览器标签页打开。取消后保留已保存的轨迹。

导入全天所有飞机时，构建当前 Compose 项目后按顺序传入分卷，例如：

```sh
cat v2026.12.18-planes-readsb-prod-0.tar.?? | docker compose run --rm -T tracker import-archive
```

每天需预留数 GB 及 PostgreSQL 额外空间。每架飞机单独提交，重复导入会覆盖同一飞机同一 UTC 日期的轨迹。仅导入飞机轨迹，长期保留，不触发实时事件。来源：[adsb.lol](https://www.adsb.lol/) · [ODbL 1.0](https://opendatacommons.org/licenses/odbl/1-0/)。

FlightTracker 使用 Go 1.27、PostgreSQL、PostGIS 和 Leaflet。前端资源随 Go 可执行文件一起发布。两种底图均使用 OpenStreetMap 在线瓦片，深色效果由浏览器本地渲染。

*仪表盘示例使用模拟航班数据。地图 © [OpenStreetMap 贡献者](https://www.openstreetmap.org/copyright)。*

## 快速开始

### 使用 Docker Compose 启动

安装 Docker Engine 和 Compose v2。macOS 用户可以使用 Docker Desktop。在项目目录中执行：

```sh
cp -n .env.example .env
# 编辑 .env，设置 POSTGRES_PASSWORD，可选填 AIRPLANES_API_KEY
docker compose up -d --wait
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
ADSBEXCHANGE_API_KEY=
FR24_API_TOKEN=
FR24_FALLBACK=true
ADSB_LOL_API_KEY=
OPENSKY_CLIENT_ID=
OPENSKY_CLIENT_SECRET=
```

`FR24_FALLBACK` 默认开启，独立于官方 FR24 采集开关。默认连续 120 秒未更新位置时，[非官方 SDK](https://github.com/JeanExtreme002/FlightRadarAPI/tree/main/go) 会向 FR24 发送跟踪呼号和匹配到的注册号。请求排除估算位置，但无法逐条核实接收来源。SDK 仅供个人教育用途，设置 `FR24_FALLBACK=false` 可关闭。

「自适应追踪与降落确认」默认适用于所有正在追踪的呼号，即使关闭补查或非官方 SDK 也生效。最后进近时可每 15 秒检查一次，失联后 30 分钟内可在机场周边 16 海里内匹配同一 ICAO 地址。付费区域检查需单独授权。配额、去重及冷却仍生效。失联 10 分钟后，追踪列表可能显示「可能已降落」，该推测不会生成降落事件或通知。可在采集频率设置中关闭自适应追踪。

点击「API 密钥」管理 adsb.lol、Airplanes.live、ADS-B Exchange、Flightradar24 和 OpenSky 凭据。仪表盘保存的凭据优先，清除后改用环境变量。

**[Flightradar24](https://fr24api.flightradar24.com/docs)** 使用 Live Flight Positions Light 接口。填写 API 令牌（不含 `Bearer`）或设置 `FR24_API_TOKEN`。在「采集频率」中设为 10–3600 秒即可启用，默认 0 停止所有 FR24 查询。呼号批量查询，新增呼号会额外即时查询。可选区域监控包括临时跟随区域，每个矩形范围最多返回 50 条。查询消耗额度，启用前请确认套餐和数据保留条款。仅采用带 ICAO 地址的近期 ADSB/MLAT 观测，过滤估算位置，该接口无法独立确认降落。

[adsb.fi](https://adsb.fi/) 默认启用，每 20 秒采集一次，无需密钥。在「采集频率」中可设置 10–3600 秒，设为 0 可停用。根据[使用条款](https://github.com/adsbfi/opendata)，仅限个人非商业用途，每秒最多请求一次。

ADS-B Exchange 需要[官方 v2 密钥](https://adsbexchange.com/api/aircraft/v2/docs)（`X-API-Key`）。默认间隔 30 秒，每个区域请求一次，其余呼号合并请求一次。启用前请根据套餐配额调整采集频率。

密钥以明文保存在 PostgreSQL 中，接口仅返回是否已配置密钥。请限制对仪表盘、数据库和备份的访问。

点击「采集频率」设置各来源间隔。adsb.lol 默认无密钥 180 秒、有密钥 12 秒，Airplanes.live 默认 12 秒，OpenSky 默认 24 秒。保存当前默认值会启用自动切换，其他自定义值保持固定。升级时旧的 12 秒设置视为自动模式。180 秒间隔下单区域每天约 480 次请求，额外查询另计。超过 60 秒未更新的飞机会退出实时列表，地图图标变为半透明。图标从最后一次定位起至少保留两分钟；若在线数据源的最短采集间隔更长，则按该间隔保留。浏览器仍每 12 秒刷新一次面板。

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

### 请求额度

「采集频率」支持按来源选择呼号和区域、仅追踪、仅区域、仅失联补查或停用。基础间隔用于追踪，区域间隔为 0 时跟随基础间隔。补查默认在连续 120 秒未获得真实位置后启动，重启或新增呼号时重新计时。OpenSky 在同一轮执行到期的区域查询和已知飞机地址的合并查询，按累计积分消耗调整频率。智能轮询跨来源共享近期位置，根据各区域近期飞机数量峰值判断是否需要补查，并降低地面静止飞机的查询频率。

点击机场图标可监控附近飞机。Focus 显示周围 30 海里内的飞机。拖动地图会暂停自动居中，再次选择航班即可恢复。失联后，橙色飞机按最后实测地速沿预测航线移动，到达自动或手动指定的目的地后停留，不据此确认降落。没有可信目的地时最多预测 30 分钟。

每日和每月请求上限为 0 表示不限。按位置请求尝试次数统计，含新增呼号、临时跟随区域和重试，计数保存在 PostgreSQL，按 UTC 日、月重置。预估按全天连续采集计算，实际次数受覆盖、合并、临时区域、重试、额度及限流影响。一次请求可能消耗多个服务商积分。OAuth 令牌请求及其他实例的用量不计入。

### 备份管理员令牌

如果 `BACKUP_ADMIN_TOKEN` 为空或未设置，FlightTracker 会在启动时自动生成随机令牌并保存在 PostgreSQL 中。旧版 Compose 文件无需修改。请在安全的终端运行 `docker compose exec tracker /tracker backup-token` 查看当前令牌。显式配置的令牌优先，长度须为 32–1000 个不含空格的可打印 ASCII 字符。

请在更换数据库卷之前单独保管令牌。默认不备份凭据；勾选后仅凭据部分加密。将凭据恢复到新数据库时，请在目标服务中将 `BACKUP_ADMIN_TOKEN` 设置为原令牌，并在恢复表单中输入同一令牌。请通过本机或 HTTPS 操作。

## 使用说明

新增追踪呼号时，系统立即单独查询一次该呼号。后续按各数据源设定的间隔更新。首次查询失败时，呼号仍保留在追踪列表中。

- **起降时间**：详情卡以设备本地时间显示 ADS-B 观测起降时间。空中飞机有可用目的地时，按直线距离和地速粗估到达时间，未考虑实际航路和等待。缺少数据时显示 `—`。ADSBDB 不提供时刻。可选在 `.env` 配置 `AEROAPI_KEY` 后重新创建容器，点击详情中的 FlightAware 查询按钮并确认，按呼号获取预计离地和着陆时间。每次查询可能计费，结果显示 5 分钟。请限制服务访问权限，避免他人使用你的配额。

服务启动时立即在后台从 OurAirports 刷新机场列表，之后每 24 小时刷新一次。校验通过的数据保存在 PostgreSQL 中。更新失败时继续使用上次成功的数据，没有缓存时使用内置机场列表。

- **查看机场附近飞机。** 在追踪框输入三字 IATA 或四字 ICAO 机场代码（例如 `HKG`、`VHHH`）。选择商业航班时，应用会把呼号发送到 ADSBDB 查询参考航线。点击机场会定位到已有区域，或用第一个区域的半径添加新区域，保留所有追踪。列表显示范围内所有飞机，包括过境飞机。机场坐标来自 [OurAirports](https://ourairports.com/data/) 的公共领域数据快照。

- **监测区域**：默认监测香港国际机场周围 35 海里。支持 1–4 个监测区域，点击「添加区域」或「编辑」即可使用当前位置、输入坐标或选用地图中心。监测半径可设为 1–250 海里。浏览器定位和系统通知需要 localhost 或 HTTPS。
- **追踪航班**：输入 ADS-B 广播呼号（如 `CPA100`），可依次添加最多 5 个呼号。点击呼号可单独跟随飞机，即使它已飞出监测区域。暂不支持转换机票上的 IATA 航班号。追踪期间仍会采集区域数据。系统按飞机地址合并报告，采用最新位置并补充缺失的身份信息。超过 60 秒未更新的飞机会退出实时列表。
- **查看航迹**：点击飞机可查看过去 24 小时的航迹。超过 5 分钟的信号间断以黄色点线连接。
- **历史记录 → 数据库保留期限**：位置和事件可分别设置为 1–3650 天，默认保留位置 7 天、事件 180 天。归档从最近一次导入起计算，默认 0 表示永久保留。设置对所有用户生效，每小时永久删除过期记录。
- **查看起降记录**：显示最近 50 条事件。通常根据 90 秒内的地面状态变化推断起降。信号中断最多 30 分钟后，如果同一架飞机重新报告地面位置、此前呼号已知且恢复时呼号相同或为空、位移合理且不超过 100 海里，可补报降落。时间为首次观测到地面状态的时间。信号缺失或错误仍可能导致漏报或误报。
- **消息推送**：分别选择 Telegram（@BotFather 提供的机器人令牌及聊天 ID，请先启动机器人）、Slack 或 Discord（Webhook 地址），保存后发送测试。关闭浏览器后服务器仍会推送追踪航班的起降事件；追踪列表为空时推送监控区域内的事件。每条消息最多尝试五次，可能重复。凭据明文保存在 PostgreSQL 中，所有用户共享，请限制访问。
- **接收通知**：开启通知后，请保持页面运行。有追踪呼号时通知所有已追踪呼号，未追踪时通知所有监测区域内的起降事件。浏览器挂起页面可能导致通知延迟或遗漏。

## GitHub Packages 容器镜像

`.github/workflows/container.yml` 工作流会在拉取请求（PR）中运行 Go 和 PostGIS 测试，并按以下规则将镜像发布到 `ghcr.io/maodijim/flighttracker`：

- 推送到 `main` 分支：发布 `:main` 和 `:sha-<短提交号>`。
- 推送稳定版标签（如 `v1.2.3`）：发布 `:1.2.3` 并更新 `:latest`。
- 推送预发布标签（如 `v1.2.3-rc.1`）：发布 `:1.2.3-rc.1`，不更新 `:latest`。

也可在 **Actions → Container image** 中手动运行工作流。发布使用内置的 `GITHUB_TOKEN`，无需配置个人访问令牌。

应用镜像支持 Linux amd64 和 arm64。首次发布到 GitHub Container Registry（GHCR）的包通常为私有。请在包设置中授予读取权限，或使用具有 `read:packages` 权限的令牌执行 `docker login ghcr.io`。

Compose 默认使用 `ghcr.io/maodijim/flighttracker:latest`。生产环境建议在 `.env` 中用 `TRACKER_IMAGE` 指定固定版本的镜像。拉取更新时执行：

```sh
docker compose up -d --pull always --no-build --wait
```

本地开发时，先执行 `docker build -t flighttracker:local .`，再执行 `TRACKER_IMAGE=flighttracker:local docker compose up -d --wait`。

## 测试

执行 `go test ./...` 和 `go vet ./...`。设置 `TEST_DATABASE_URL` 后，还会运行起降事件的 SQL 测试。建议使用独立的 PostGIS 测试数据库。
