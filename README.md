# Re-WebchatQQ（QQWeb）legacy 分支

QQWeb 的 **Linux / 老浏览器内核兼容版**。同一套 Go 网关（HTTPS、配对、会话、OneBot 转发、媒体代理）之上，提供纯服务端渲染的极简 HTML 客户端：`/legacy/pair`、`/legacy`、`/legacy/chat`、`/legacy/send`。

## 分支定位

- 平台：**Linux**（amd64 / arm64 交叉编译）；Windows GUI、WebView2、系统托盘只属于 `main` 分支。
- 界面：面向老 Safari / 老 WebView / iOS 8.4.1 等设备：无 JS、无 `fetch`、无 `async/await`、无现代 CSS 变量/`dvh`/`aspect-ratio`，使用普通 HTML 表单和页面跳转。
- 鉴权：**废除服务端主机确认**。配对码或访问令牌有效即直接创建会话；设备指纹 / `deviceToken` 仅用于后续免重复登录。
- 保留的安全能力：HTTPS、配对码 / 访问令牌、会话吊销、审计、限速、Host/Origin/X-QQWeb、媒体白名单、隧道入口只信 `CF-Connecting-IP`。

## 能力

- 极简登录页：输入配对码或访问令牌即可进入；支持设备名称。
- 会话列表：群聊、好友，支持搜索。
- 聊天页：显示最近 30 条消息，文本、图片（走 `/media` 代理）、基础表情/文件/卡片占位。
- 发送文本：普通表单 POST 到 OneBot（群聊 `send_group_msg` / 私聊 `send_private_msg`）。
- 现代浏览器仍可访问 `/pair` 与 `/` 的现代前端；legacy 客户端单独走 `/legacy/*`。

## 目录

    auth.go              配对码/访问令牌/设备/会话（有效凭据直接授权）
    legacy.go            legacy 极简客户端：服务端渲染 + 表单处理
    main.go              路由、配置、HTTPS 启动
    backend.go           Backend 抽象（onebot11；milky 占位）
    bootstrap.go         现代接口聚合（Linux 上同样可用）
    netsec.go / tls.go / catrust.go / console.go / tunnel.go / managed.go
    web/                 现代前端资源（legacy 分支不主动使用）
    legacy 页面由 legacy.go 内嵌生成，不依赖前端 JS。

## 从源码构建（Linux）

需要 Go ≥ 1.24。Linux 下网关为无 GUI 服务，直接用平台默认构建：

    GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o qqweb-linux-amd64 .
    GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o qqweb-linux-arm64 .

在 Windows 上交叉编译：

    $env:GOOS="linux"; $env:GOARCH="amd64"; go build -trimpath -ldflags "-s -w" -o qqweb-linux-amd64 .
    $env:GOOS="linux"; $env:GOARCH="arm64"; go build -trimpath -ldflags "-s -w" -o qqweb-linux-arm64 .

## Linux 运行

    ./qqweb-linux-amd64
    # 默认 HTTPS 8443，HTTP 8080 只跳转
    # 首次启动生成 qqweb.json、certs/、data/、logs/、cache/

本机打开 `https://127.0.0.1:8443/legacy/pair`。远程设备打开 `https://<服务器IP>:8443/legacy/pair`；现代设备可用 `/pair` 与 `/`。

QQWeb 网关本身是独立 HTTP 服务：通过 `qqweb.json` 的 `onebotHttp` / `onebotWs`（及 token）连接 OneBot v11 协议端。
Linux 上 `managed.go` 仅用于自动管理运行在同目录 `runtime/snowluma` + `runtime/node` 的 Node 协议端；如果没有 Linux 运行时，可把 `QQWEB_MANAGED=0` 并手工运行兼容 OneBot v11 的服务。

`https://127.0.0.1:8443/console` 是本机控制台：查看配对码、设备、日志、修改端口、重启协议端、退出等。

## 环境变量

- `QQWEB_MANAGED=0` 关闭托管（手工提供 OneBot HTTP/WS）
- `QQWEB_NODE=<node>` 指定 Node 路径
- `QQWEB_HEADLESS=1` / `QQWEB_NO_BROWSER=1` 无窗口/不自动打开浏览器（Linux 默认无 GUI）

## 安全说明

- 回环 `127.0.0.1` 免配对；其它来源必须持有有效会话。
- 配对码 / 访问令牌是唯一首次准入条件；不再要求主机点“允许”。
- 隧道流量经独立内部监听并改写 RemoteAddr 为非回环，不能冒充本机。
- 所有数据放在程序目录的 `data/ certs/ cache/ logs/` 与 `qqweb.json`。

## 第三方

- SnowLuma（OneBot v11 协议端，按其许可单独使用；Linux 运行时需自行准备）
- gorilla/websocket、skip2/go-qrcode、x/sys
- 本分支不包含 Windows WebView2 / systray 相关实现。
