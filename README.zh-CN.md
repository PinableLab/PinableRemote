<div align="center">

<img src="docs/assets/banner.png" alt="MyVNC" width="500">

**纯 Go 编写的高速 VNC / 远程桌面查看器,支持 Windows 与 macOS。**

[English](README.md) · 简体中文

[![Listed on Awesome MyGo](https://awesomemygo.dev/badge.svg)](https://awesomemygo.dev/apps/myvnc)

</div>

MyVNC 是面向 Windows 与 macOS 的 VNC (RFB) 与微软远程桌面 (RDP) 原生查看器,由纯 Go
与 [MyGo](https://github.com/egoist/mygo) 构建 — 无 Electron,无运行时依赖。
它是 [TigerVNC](https://github.com/TigerVNC/tigervnc) 查看器的移植版,并扩展了
苹果远程桌面 (ARD) 高性能媒体通路、自适应画质与文件传输。

## 截图

<p align="center">
  <img src="docs/assets/screenshot-home.webp" alt="MyVNC 主页的计算机卡片" width="100%">
</p>

## 特性

- **一个应用,两种协议。** 标准 VNC 会话之外,通过嵌入系统远程桌面
  ActiveX 控件支持 RDP — 地址填 `rdp://host[:port]` 即可。NLA、
  RemoteFX/H.264、音频与剪贴板均由 Windows 自身处理。
- **标签页。** 一个窗口里同时开多个会话,VNC、ARD 与 RDP 可以混开,
  每个会话一个标签页。后台标签页保持连接并自动重连;切回前台之前,
  它静音,高性能视频流降到每秒 2 帧。
- **苹果远程桌面高性能通路。** HEVC 4:4:4 或 H.264 经 SRTP 传输,以 Mac
  源帧率解码,经 Media Foundation (D3D11/DXVA) 走 GPU;含 NAT 打洞、
  乱序重排,安装 MFT 后支持 AV1。已对 macOS 27.2 实测约 50 fps。
- **自适应画质。** 每次更新都测量吞吐、RTT 与抖动;JPEG 质量档位、
  H.264 码率与 GOP 随链路调整。提供 LAN / WAN / 移动网络预设,以及
  PiKVM 风格的视频面板(模式、质量、最高帧率、GOP、显示方向)。
- **完整的 TigerVNC 协议覆盖。** RFB 3.3 / 3.7 / 3.8 与 Apple 3.889;
  None、VncAuth、Plain、VeNCrypt X509、RSA-AES、MSLogonII、ARD DH 及会话
  加密;Raw、CopyRect、RRE、Hextile、Tight、ZRLE、ARD、MVS、H.264、AV1;
  QEMU 扩展按键、fence、持续更新、远端改尺寸、LED 同步、QEMU 音频。
- **与 Mac 互传文件。** 从资源管理器把文件拖到会话窗口即上传;会话菜单
  可下载文件、目录与符号链接。Windows 剪贴板里的文件会进入 Mac 的
  Downloads 文件夹。
- **Parsec 风格界面。** 带实时缩略图的计算机卡片、无边框会话窗口与
  悬浮面板、统计 HUD(帧率、解码耗时、码率、丢帧)、WinUI 11 视觉、
  浅色/深色/跟随系统主题。中文与英文界面。
- **默认安全。** 安全等级指示、弱加密类型拒绝、证书与主机密钥首次
  信任确认、密码弱化警告、日志写入 `runtime-remote.log`。

## 安装

从 [Releases](https://github.com/si-mods/MyVNC/releases) 下载
`MyVNC-Setup-<版本>-amd64.exe`(安装版)或免安装的
`MyVNC-<版本>-amd64.exe`。两者均由 CI 构建并附 SHA256 校验,无需安装
任何运行时。

macOS 请从源码构建:`go tool mygo build` 生成
`build/darwin-arm64/MyVNC.app`。VNC 与 ARD 会话在两个平台都可用;
RDP 仅限 Windows。

## 使用

- 添加计算机时，优先选择 Apple 远程桌面或 Windows 远程桌面（RDP）。这两种模式使用对应系统内置的服务，不需另装服务端，但被控电脑仍需启用相应功能并授权账户。VNC 为兼容模式，需要被控电脑提供并开启 VNC 服务。手动填入协议前缀或端口（例如 `rdp://host:3399`）可覆盖默认值。
- Apple 远程桌面中的「记住密码」仅用于连接认证；若连接后看到 macOS 锁屏或登录界面，仍需在远程画面上解锁或登录。
- 命令行:`MyVNC.exe [host[:port]]`、`MyVNC.exe ard://host[:port]` 或
  `MyVNC.exe rdp://host[:port]`。地址可带协议前缀:`vnc://` 与 `ard://`
  都是 VNC/RFB(Mac 的 ARD 方言无论带不带上缀都会自动识别),`rdp://`
  走远程桌面;其它前缀在连接前就被拒绝。兼容 TigerVNC 命令行选项(完整列表见 `MyVNC.exe -h`)。
- 会话内:悬浮面板查看统计与视频设置;Ctrl+Alt+Del 发送三键;在主页
  卡片上右键可移除。
- 标签页:每台计算机在标题栏里占一个标签页;`+` 显示计算机卡片,可再
  打开一台。打开已有标签页的计算机时,直接切到那个标签页。全屏时,会话
  面板顶部列出所有标签页。快捷键(快捷修饰键,默认 Ctrl+Alt):

  | 按键 | 作用 |
  |---|---|
  | Ctrl+Alt+Page Down / Page Up | 下一个 / 上一个标签页 |
  | Ctrl+Alt+1 … 8 | 第 1 … 8 个标签页 |
  | Ctrl+Alt+9 | 最后一个标签页 |
  | Ctrl+Alt+T | 计算机列表(`+` 标签页) |
  | Ctrl+Tab / Ctrl+Shift+Tab | 下一个 / 上一个标签页(没有会话接管按键时) |
  | Ctrl+Alt+Shift+Q | 关闭远程桌面标签页 |

  没有关闭 VNC 标签页的快捷键;请用标签页的关闭按钮或"断开连接"。

## 构建

需要 Go 1.27+。RDP(内嵌 ActiveX 控件)仅 Windows;查看器本身也可在
macOS 上构建。

```
go tool mygo dev     # 以实时重载运行
go test ./...        # 测试
go tool mygo build   # 构建 exe 与安装包到 build/(macOS 为 MyVNC.app)
```

Windows 程序的名称、版本和图标来自 `mygo.json` 和 `resources/icon.png`。
修改这些品牌字段、版本或图标后，先运行 `go generate .` 并提交更新的
资源对象。`go run ./tools/winbrand -check` 可检查生成文件是否同步。

## 文档

| 文档 | 内容 |
|---|---|
| [隐私屏幕](docs/privacy-screen.md) | 实体屏幕隐私策略及验收步骤 |
| [docs/rdp.md](docs/rdp.md) | RDP 会话:用法、凭据、限制 |
| [docs/tabs.md](docs/tabs.md) | 标签页:一个窗口里的多个会话 |
| [docs/bandwidth.md](docs/bandwidth.md) | 链路测量、画质策略、服务端配合项 |
| [docs/ard-drag.md](docs/ard-drag.md) | ARD 拖放与文件传输的实现细节 |
| [docs/RELEASING.md](docs/RELEASING.md) | 发布流程 |
| [ROADMAP.md](ROADMAP.md) | 版本历史、已知限制、待办 |

## 许可证

GNU General Public License, version 2 — 见 [LICENSE](LICENSE)。

部分代码派生自 TigerVNC,Copyright (C) 1999-2025 TigerVNC Team
及众多贡献者(详见各文件),并包含 TightVNC/RealVNC 的代码。第三方项目
与许可证:[README.third-party.md](README.third-party.md)。

## 致谢

TigerVNC(查看器核心)、remotex(ARD 媒体通路)、MyGo(界面)、GoRex(外观)、
purego、go-text/typesetting、golang.org/x/image 与 x/text、Lucide(图标)、
FFmpeg、PyCryptodome、Parsec(交互灵感)。完整署名见
[README.third-party.md](README.third-party.md)。

## Desktop 托管路径

| 位置 | 用途 |
| --- | --- |
| `$PINABLE_HOME/data/pinable-remote/` | `PINABLE_REMOTE_DATA_DIR`，GUI、设备清单与托管连接使用同一份 `config.json`、`known_hosts.json` 和 `thumbnails/` |
| `$PINABLE_HOME/logs/pinable-remote/` | `PINABLE_REMOTE_LOG_DIR`，`runtime-remote.log`（mlog，10 MiB 轮转，最多 3 份、14 天；不记录地址、凭据及传输内容） |
| 系统凭据库 | 记住的密码仍使用原服务名和服务器键，不复制到数据目录 |
| Desktop 指定的组件临时目录 | MyGo 实例转发与临时文件；应用按受管数据根区分实例 |

独立程序保留历史配置目录：Windows `%APPDATA%/PinableRemote`、macOS `~/Library/Application Support/PinableRemote`、Linux `${XDG_CONFIG_HOME:-~/.config}/PinableRemote`。旧版也可能用同级 `MyVNC` 或 `pinable-remote`。托管模式使用独立新目录，不读取、移动或删除旧配置、连接列表、缩略图或日志；因此不会自动出现原有远程设备，需重新配置。文件传输写到使用者选择的目录，那是用户文件，不属于程序状态。MyGo 当前对过长的套接字路径会回退到系统临时目录；Desktop 应使用短的稳定临时路径。

有 Desktop 托管标记但未收到有效的绝对数据路径时，Remote 直接报错，不回退到旧目录。GUI 同时要求显式日志路径，只有读取设备清单的辅助入口不要求日志路径。
