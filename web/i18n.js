const zh = {
  "Polling & request limits": "采集频率与请求上限",
  "Counts reset at midnight UTC and on the first of each month. Limits count position requests, including retries, in this installation. Provider credits may differ.":
    "按 UTC 每日零点和每月 1 日重置。统计本实例的位置请求，含重试。服务商计费额度可能不同。",
  "Area interval 0 follows the base interval. Limits of 0 are unlimited. Fallback only checks tracked flights after the signal gap. Daily estimates assume continuous polling and exclude extra lookups.":
    "区域间隔为 0 时跟随基础间隔。请求上限为 0 表示不限。仅补查模式会在失联达到设定时长后查询追踪航班。预估按全天连续采集计算，不含额外查询。",
  Mode: "模式",
  "Areas only": "仅监控区域",
  "Fallback only": "仅失联补查",
  "Base interval (s)": "基础间隔（秒）",
  "Area interval (s)": "区域间隔（秒）",
  "Signal gap (s)": "失联时长（秒）",
  "Strategy": "轮询策略",
  "Smart": "智能",
  "Standard": "标准",
  "Alternating": "交替",
  "Flight dedup (s)": "航班去重（秒）",
  "Area dedup (s)": "区域去重（秒）",
  "Min. coverage (%)": "最低覆盖率（%）",
  "Resample (min)": "重新采样（分钟）",
  "Allow paid coverage checks": "允许付费覆盖补查",
  "Daily limit": "每日请求上限",
  "Monthly limit": "每月请求上限",
  "Today: {0} · Month: {1}": "今日：{0} 次 · 本月：{1} 次",
  "Scheduled estimate: {0}/day": "预计定时请求：{0} 次/天",
  "Remaining now: {0}": "当前剩余：{0} 次",
  "Minimum nonzero interval: {0}s": "非零间隔至少为 {0} 秒",
  Standby: "待命",
  "Disabled by server": "服务器已禁用",
  "Error cooldown": "异常冷却中",
  "Base interval (s, 0 = off)": "基础间隔（秒，0 关闭）",
  "Area polling includes followed aircraft. Area interval 0 uses the base interval.": "区域采集包含临时跟随区域。区域间隔为 0 时使用基础间隔。",
  "Between batches (s)": "批次间隔（秒）",
  "Error cooldown (s)": "异常冷却（秒）",
  "Lookup timeout (s)": "查询超时（秒）",
  "Each batch checks all eligible callsigns, up to four at a time. Each callsign uses one or two requests.": "每批补查所有符合条件的呼号，最多同时查 4 个。每个呼号请求 1–2 次。",
  "Requests: {0} today · {1} this month": "请求次数：今日 {0} · 本月 {1}",
  "Request limit reached": "已达请求上限",
  Disabled: "已停用",
  "No tracked flights": "暂无追踪航班",
  "Tracked callsigns only": "仅追踪呼号",
  "Callsigns and areas": "呼号和监控区域",
  "Flightradar24 API token": "Flightradar24 API 令牌",
  "Saved. Clearing this key disables Flightradar24.":
    "已保存。清除后将停用 Flightradar24。",
  "Clear the saved Flightradar24 token?": "清除已保存的 Flightradar24 令牌？",
  "Enter the token without Bearer. Set the FR24 interval in Polling. Scheduled and immediate lookups use credits.":
    "填写令牌时无需加 Bearer。在「采集频率」中设置 FR24 间隔。定时采集和新增航班时的即时查询都会消耗额度。",
  "FR24: 0 disables polling. Set 10–3600 seconds to enable. Area queries can consume credits quickly (up to 50 results per box).":
    "FR24：0 表示停用，设置 10–3600 秒启用。区域查询可能快速消耗额度，每个矩形区域最多返回 50 条。",
  Estimated: "预测位置",
  "Signal lost {0} min ago · ~{1} NM": "失联 {0} 分钟 · 预计飞行 {1} 海里",
  "Estimated · Low confidence": "预测位置 · 可信度低",
  "Estimated · Very low confidence": "预测位置 · 可信度极低",
  "Prediction ended near destination · Arrival unconfirmed": "预测航迹止于目的地附近 · 尚未确认抵达",
  "Last measured values": "最后实测数据",
  "Resize flight details": "调整航班详情高度",
  "More details": "更多详情",
  ETA: "预计到达",
  "adsb.fi · Disabled · Configure": "adsb.fi · 已停用 · 设置",
  "adsb.fi: 20 seconds by default. Set 0 to disable it. Personal, non-commercial use only.":
    "adsb.fi：默认每 20 秒采集一次，设置为 0 可停用。仅限个人非商业用途。",
  "ADS-B Exchange API key": "ADS-B Exchange API 密钥",
  "Saved. Clearing this key disables ADS-B Exchange.":
    "已保存。清除后将停用 ADS-B Exchange。",
  "Clear the saved ADS-B Exchange key?": "清除已保存的 ADS-B Exchange 密钥？",
  "Requires a direct v2 API key. Default interval: 30 seconds. Each area and callsign batch counts toward your quota.":
    "需要官方 v2 API 密钥。默认间隔 30 秒。每个区域查询和每批呼号查询都会消耗配额。",
  "Estimated distance progress": "预计航程进度",
  "Assumes ADSBDB destination": "按 ADSBDB 参考目的地估算",
  Webhooks: "消息推送",
  "Server alerts": "服务器通知",
  "Receive takeoff and landing alerts for tracked callsigns, or monitoring areas when the watchlist is empty. The server sends alerts even with this tab closed.":
    "接收追踪航班的起降通知。追踪列表为空时接收监控区域内的起降通知。关闭网页后服务器仍会发送通知。",
  "Send test": "发送测试",
  "Enabled channels": "已启用渠道",
  "No channels enabled": "暂未启用通知渠道",
  "Bot token": "机器人令牌",
  "Incoming webhook URL": "Webhook 地址",
  "Test sent": "已发送测试通知",
  "Channel removed": "已移除通知渠道",
  "Channel enabled": "已启用通知渠道",
  "Delivery failed": "发送失败",
  "Invalid credentials": "凭据无效",
  "Landing detected after signal gap": "信号恢复后发现已降落",
  "Check or correct route": "核对或修正航线",
  "Departure date": "出发日期",
  "Defaults to your local date at takeoff or first sighting. Adjust for the departure airport.":
    "默认使用起飞或首次发现时的本地日期。请按出发机场当地时间调整。",
  "Save route": "保存航线",
  "Clear correction": "清除修正",
  "Automatic web search": "自动网络搜索",
  "Brave Search uses the flight number and date. Requests may cost money. Set 0 to disable.":
    "Brave Search 会使用航班号和日期搜索，可能产生费用。设为 0 可关闭。",
  "Daily limit (UTC)": "每日上限（UTC）",
  "Manual correction": "手动修正",
  "Web estimate": "网络搜索推测",
  "Requests today": "今日请求",
  "Key saved": "已保存密钥",
  "Enter two different airport codes": "请输入两个不同的有效机场代码",
  "Search unavailable": "搜索暂不可用",
  "Route conflicts with observed airport": "航线与观测机场不符",
  "Reference route conflicts with aircraft position": "参考航线与飞机实际位置不符",
  "Remove key": "移除密钥",
  "Already saved": "已存在",
  "Search flight history": "搜索航班历史",
  "Recording source": "记录来源",
  "All recordings": "全部记录",
  "Live recordings": "实时采集记录",
  "Up to 100 matches per source · Local time":
    "每个来源最多 100 条记录 · 本地时间",
  Recorded: "实时采集",
  Imported: "导入归档",
  "Imported archives": "已导入的归档",
  "Import daily archive": "导入每日归档",
  Import: "导入",
  "Select all parts of one release (.aa, .ab, …), a tar, or a compressed trace. Keep this tab open. Cancel keeps saved aircraft.":
    "选择同一版本的全部分卷（.aa、.ab 等）、tar 文件或单架飞机的压缩轨迹。请保持此标签页打开。取消后保留已保存的飞机。",
  "Import scope": "导入范围",
  "All aircraft": "所有飞机",
  "Specific aircraft": "指定飞机",
  "Tracked callsigns": "已追踪的呼号",
  "Aircraft in monitoring areas": "监控区域内的飞机",
  "Each matching aircraft saves its full day. Worldwide imports may use several GB.":
    "每架匹配的飞机将保存全天轨迹。全球数据可能占用数 GB。",
  "Start import": "开始导入",
  "Cancel import": "取消导入",
  "Import cancelled": "已取消导入",
  "Import complete": "导入完成",
  Processed: "已处理",
  "Saved aircraft": "已保存飞机",
  Skipped: "已跳过",
  "Invalid traces": "无效轨迹",
  Importing: "正在导入",
  "No tracked callsigns": "暂无追踪呼号",
  "Archive date": "归档日期",
  "Database retention": "数据库保留期限",
  "Positions (days)": "位置记录（天）",
  "Flight events (days)": "飞行事件（天）",
  "Days since import (0 = unlimited)": "导入后保留天数（0 表示永久）",
  "Hourly cleanup permanently deletes expired records for all users.":
    "每小时自动永久删除所有用户的过期记录。",
  "Shorten retention and permanently delete expired records at cleanup?":
    "缩短保留期并在清理时永久删除过期记录？",
  "Retention saved": "保留期限已保存",
  "Retention unavailable": "无法读取或保存保留期限",
  "Invalid or incomplete archive": "归档无效或分卷不完整",
  "Aircraft not found": "未找到该飞机",
  "Import failed": "导入失败",
  "Local history · Last 7 days": "本地历史 · 最近 7 天",
  History: "历史记录",
  "Replay track": "回放轨迹",
  "History · Last 7 days": "历史记录 · 最近 7 天",
  "Recording position": "回放进度",
  "Back to live": "返回实时",
  Play: "播放",
  Pause: "暂停",
  Paused: "已暂停",
  "Adaptive tracking and landing recovery": "自适应追踪与降落确认",
  "Applies to all tracked callsigns, even with fallback disabled. Approach checks may increase request usage.": "适用于所有追踪呼号，即使关闭补查也生效。进近时可能增加请求用量。",
  "Checking for landing": "正在确认降落",
  "Likely landed": "可能已降落",
  "Likely parked": "推测已停机",
  "Waiting for next flight": "等待下次航班",
  "Signal lost": "信号丢失",
  Landed: "已降落",
  Resume: "继续追踪",
  "Callsign, hex, registration, model or operator":
    "呼号、飞机地址、注册号、机型或运营商",
  Search: "搜索",
  Close: "关闭",
  "Latest 100 matches · Local time": "最近 100 条匹配记录 · 本地时间",
  "No recorded positions": "暂无位置记录",
  "Last known position. Following resumes when the signal returns.":
    "已定位到最后记录的位置，信号恢复后将自动跟随。",
  "Recorded positions": "历史采样点",
  "Nearby aircraft within 30 NM: {0}": "30 海里内的附近飞机：{0}",
  "Nearby traffic unavailable": "附近飞机查询暂不可用",
  Unconfirmed: "未确认",
  "Airport inferred from ground position": "根据地面位置推测机场",
  "No nearby airport matched the ground position.":
    "地面位置未匹配到附近机场。",
  "adsb.lol API key": "adsb.lol API 密钥",
  "Default polling: 180s without a key, 12s with a key. Check your quota before using shorter intervals.":
    "默认采集间隔：无密钥 180 秒，有密钥 12 秒。缩短间隔前请确认配额。",
  "Saved. Clearing this key restores anonymous access.":
    "已保存。清除后恢复匿名访问。",
  "Clear the saved adsb.lol key?": "确认清除已保存的 adsb.lol 密钥？",
  Polling: "采集频率",
  "Polling intervals": "采集间隔",
  Defaults: "恢复默认",
  "Seconds between requests for each source. Changes apply to all users.":
    "各数据源的采集间隔（秒）。修改对所有用户生效。",
  "10–3600 seconds (OpenSky: 24–3600). OpenSky credit limits may delay requests.":
    "可设为 10–3600 秒（OpenSky：24–3600 秒）。积分限制可能延长 OpenSky 的实际间隔。",
  "Positions older than 60 seconds disappear until the next update.":
    "超过 60 秒未更新的位置会暂时从地图消失，直到下次更新。",
  "Polling intervals saved": "采集间隔已保存",
  "Create an API client ↗": "创建 API 客户端 ↗",
  "Client ID": "客户端 ID",
  "Client secret": "客户端密钥",
  "Compare route": "核对航线",
  "Clear saved OpenSky credentials?": "清除已保存的 OpenSky 凭据？",
  "Saved. Clearing these credentials disables OpenSky.":
    "已保存。清除后将停用 OpenSky。",
  Online: "在线",
  "Not configured": "未配置",
  "Rate limited": "限流中",
  "Partial data · Rate limited": "部分数据，限流中",
  "Partial data": "部分数据",
  "No API key": "未配置密钥",
  "Write failed": "写入失败",
  "Auth failed": "认证失败",
  Pending: "等待查询",
  "Request failed": "请求异常",
  "{0} credits left": "剩余 {0} 积分",
  "Next check after {0}": "下次查询不早于 {0}",
  "Looking up…": "查询中…",
  "Monitoring areas": "监测区域",
  "Monitor nearby aircraft": "监控附近飞机",
  "+ Add area": "＋ 添加区域",
  "Remove area": "移除区域",
  "Up to 5 callsigns and 4 areas": "最多追踪 5 个呼号、监测 4 个区域",
  "Alerts cover tracked callsigns, or all monitored areas when no callsigns are tracked.":
    "追踪时通知所有已追踪呼号的起降，否则通知全部监测区内的起降。",
  "Check FlightAware times": "查询 FlightAware 起降时间",
  "This FlightAware lookup may incur charges. Continue?":
    "本次 FlightAware 查询可能收费，是否继续？",
  "No matching flight times": "没有匹配的航班时间",
  "Time lookup failed": "起降时间查询失败",
  "Observed takeoff": "观测起飞",
  "Observed landing": "观测降落",
  "Actual takeoff": "实际起飞",
  "Est. takeoff": "预计起飞",
  "Est. landing": "预计降落",
  "Rough ETA": "粗略预计到达",
  "Local time": "设备本地时间",
  "Direct distance / ground speed": "直线距离 ÷ 当前地速",
  "Center map on tracked aircraft": "定位到追踪中的飞机",
  "Waiting for signal. The map will follow the aircraft when it returns.":
    "正在等待信号，恢复后地图将自动跟随该飞机。",
  "FlightTracker · Flight Radar": "FlightTracker · 航班雷达",
  "Flight Radar": "航班雷达",
  Language: "语言",
  "Connecting…": "连接中…",
  "Callsign or airport, e.g. HKG": "航班呼号或机场代码，如 HKG",
  "Callsign or airport code": "航班呼号或机场代码",
  Track: "追踪",
  Stop: "停止",
  Aircraft: "飞机",
  "Flight events": "起降记录",
  "API key": "API 密钥",
  "Map style": "选择底图",
  "Street · OSM": "街道 · OSM",
  "Dark · OSM": "深色 · OSM",
  "◎ Recenter": "◎ 返回监测区",
  Airborne: "空中",
  Ground: "地面",
  Selected: "选中",
  "Close flight details": "关闭航班详情",
  "Track this callsign": "持续追踪此呼号",
  "Airplanes.live API key": "Airplanes.live API 密钥",
  "Paste a new API key": "粘贴新密钥",
  "Changes take effect on the next update.": "下一轮采集时生效。",
  Save: "保存",
  "Clear saved key": "清除已保存密钥",
  Cancel: "取消",
  "Monitoring area": "监测区域",
  Latitude: "纬度",
  Longitude: "经度",
  "Radius (NM)": "半径（海里）",
  "My location": "我的位置",
  "Map center": "地图中心",
  "Estimate from IP": "使用 IP 粗略定位",
  "GeoJS can estimate your city using your public IP. Clicking below contacts GeoJS. A VPN may affect accuracy.":
    "可使用 GeoJS 按公网 IP 估算城市位置。点击后浏览器会连接 GeoJS，VPN 可能影响结果。",
  "Changes apply to all users on the next update.":
    "设置对整个服务生效，下一轮采集时更新。",
  "Apply area": "应用范围",
  "Map unavailable. Check your connection and reload.":
    "底图加载失败，请检查网络后刷新页面。",
  "No flight events yet": "暂无起降记录",
  "Waiting for nearby aircraft…": "等待附近的飞机信号…",
  "Unknown model": "未知机型",
  Altitude: "高度",
  Heading: "航向",
  Updated: "更新",
  "Last seen": "最后信号",
  "Looking up airports…": "正在查询起降机场…",
  "No airport information available": "暂无起降机场信息",
  "Route unavailable. Retrying shortly.": "航线查询暂不可用，稍后自动重试",
  "Reference route · ADSBDB": "参考航线 · ADSBDB",
  "Departure matched · Destination estimated": "起飞位置已匹配 · 目的地为推测",
  "Arrival matched · Origin estimated": "降落位置已匹配 · 起点为推测",
  "Observed location differs from the reference route. Airports unconfirmed.":
    "起降位置与参考航线不符，暂无法确认机场",
  Origin: "起飞机场",
  Destination: "目的地机场",
  "View airport and nearby aircraft": "查看机场及附近飞机",
  "Recorded within 3 km · Last 24 hours": "过去 24 小时 · 3 公里范围内的记录",
  "Loading activity…": "正在加载起降记录…",
  "No recorded activity": "暂无起降记录",
  "Activity unavailable": "无法加载起降记录",
  "Landings": "降落架次",
  "Takeoffs": "起飞架次",
  "Distinct aircraft": "不同飞机数量",
  "min per point · Device time": "分钟/点 · 设备时间",
  "Last": "最近",
  "Hours": "小时",
  "Days": "天",
  "Apply": "应用",
  "Retention (days)": "保留天数",
  "Peak": "高峰",
  "Could not load flight path": "轨迹加载失败",
  "Disable alerts": "关闭起降通知",
  "Enable alerts": "开启起降通知",
  "Allow notifications on HTTPS or localhost.":
    "请在 HTTPS 或 localhost 下允许通知。",
  "Alerts enabled for the tracked flight or, when idle, all nearby takeoffs and landings.":
    "已开启：追踪时仅提醒指定呼号，否则提醒附近所有起降。",
  "Collecting…": "采集中…",
  "Connection error": "连接异常",
  "Saved. Clearing this key restores the environment key.":
    "已保存。清除后将使用环境变量中的密钥。",
  "Saved. Clearing this key disables Airplanes.live.":
    "已保存。清除后将停用 Airplanes.live。",
  "Using the environment key. A saved key takes priority.":
    "正在使用环境变量中的密钥。保存后优先使用新密钥。",
  "No API key configured": "尚未配置密钥",
  Edit: "编辑",
  "Edit monitoring area": "编辑监测区域",
  Tracking: "追踪中",
  "Waiting for signal": "等待信号",
  "Switched to {0}. Nearby aircraft will appear on the next update.":
    "已切换到 {0}，附近飞机将在下一轮采集后更新。",
  "Loading monitoring area. Try again shortly.":
    "正在加载监测区域，请稍后重试。",
  "Location requires HTTPS or localhost.": "定位需要 HTTPS 或 localhost。",
  "Geolocation unavailable. Use the map center or IP location.":
    "浏览器不支持设备定位，请使用地图中心或 IP 定位。",
  "Locating… Allow location access in your browser.":
    "正在定位，请允许浏览器访问位置…",
  "Location found within {0} m. Select Apply area to update.":
    "已定位，精度约 {0} 米。点击「应用范围」更新监测区域。",
  "Location denied. Enable location access in browser and system settings, then retry.":
    "位置权限被拒绝。请在网站设置和系统定位服务中允许此浏览器访问位置，然后重试。",
  "Location unavailable. Retrying…": "暂时没有获取到位置，正在重试…",
  "Location timed out": "定位超时",
  "Location unavailable": "设备无法提供位置",
  "{0}. Check location services and Wi-Fi or try IP location.":
    "{0}。请检查系统定位服务和 Wi-Fi，或使用下方的 IP 定位。",
  "Estimating city…": "正在估算城市位置…",
  "Unknown city": "未知城市",
  "IP estimate: {0}. Check the location before applying.":
    "IP 估算位置：{0}。请核对后点击「应用范围」。",
  "IP lookup failed. Move the map to your area and choose Map center.":
    "IP 定位失败。可关闭弹窗，拖动地图到目标区域，再选择「地图中心」。",
  "Saved key cleared": "已清除保存的密钥",
  "Key saved. It will be checked on the next update.":
    "密钥已保存，下一轮采集时验证。",
  "Clear the saved Airplanes.live key?":
    "确认清除已保存的 Airplanes.live 密钥？",
  "Request failed. Try again.": "请求失败，请重试。",
  "Zoom in": "放大",
  "Zoom out": "缩小",
};

// Existing API responses and persisted event records use Chinese labels.
const apiLabels = {
  "需要 1–4 个区域，最多追踪 5 个呼号": "Keep 1–4 areas and up to 5 callsigns.",
  该监测区域已存在: "This area is already monitored.",
  "配置已更改，请刷新后重试": "Settings changed. Refresh and try again.",
  起飞: "Takeoff",
  降落: "Landing",
  在线: "Online",
  未配置密钥: "No API key",
  请求异常: "Request failed",
  部分数据: "Partial data",
  限流中: "Rate limited",
  "部分数据，限流中": "Partial data · Rate limited",
  写入失败: "Write failed",
  数据库操作失败: "Database error",
  无效参数: "Invalid settings",
  密钥更新失败: "Could not update API key",
  "未找到机场，请检查 IATA 三字码或 ICAO 四字码":
    "Airport not found. Check the three-letter IATA or four-letter ICAO code.",
  "请检查坐标、范围和呼号": "Check the coordinates, radius and callsign.",
  "请输入有效的 API Key（不含空格或换行）":
    "Enter a valid API key without spaces or line breaks.",
};
let locale = localStorage.getItem("language") === "zh-CN" ? "zh-CN" : "en";
function t(key, ...args) {
  const text = locale === "zh-CN" ? (zh[key] ?? key) : key;
  return text.replace(/\{(\d+)\}/g, (_, n) => args[n]);
}
function apiLabel(value) {
  return locale === "zh-CN" ? value : (apiLabels[value] ?? value);
}
const labels = [];
for (const element of document.querySelectorAll(
  "[data-i18n], [placeholder], [aria-label]",
)) {
  if (element.hasAttribute("data-i18n"))
    labels.push([
      element,
      "textContent",
      element.textContent.trim().replace(/\s+/g, " "),
    ]);
  for (const attr of ["placeholder", "aria-label"]) {
    if (element.hasAttribute(attr))
      labels.push([element, attr, element.getAttribute(attr)]);
  }
}
function localizePage() {
  document.documentElement.lang = locale;
  document.getElementById("language").value = locale;
  for (const [el, attr, key] of labels) {
    if (attr === "textContent") el.textContent = t(key);
    else el.setAttribute(attr, t(key));
  }
}
localizePage();
