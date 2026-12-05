# AGFNEW Server

> **免责声明 / Disclaimer**
>
> 本仓库仅包含个人学习与研究用途的 Go 服务端源代码。**本仓库不包含任何原版游戏客户端、APK、美术/音频资源、热更资源（CDN）、游戏数值配表（JSON/Lua）或玩家存档数据**。运行完整游戏服务需使用您合法自备的游戏数据与客户端（BYOD）。

基于 Go 编写的《机动战姬：聚变》（Artery Gear: Fusion）服务端重实现源码，采用 **GNU General Public License v3.0 (GPL-3.0)** 开源协议。

## 目录结构

- `main.go` / `server_runner.go`：服务端主入口与生命周期管理（TCP / HTTP / GM 服务启停与优雅保存）
- `network/`：TCP 长连接战斗/聊天/RTA 网关与 HTTP `/AppInterface`、热更静态路由
- `handler/`：各业务协议处理器
- `combat/`：回合制战斗引擎与技能执行逻辑（内嵌纯自研规则 DSL）
- `storage/`：SQLite 全局库与分片玩家存档持久化
- `config/`：游戏配表结构、校验及外置衍生表加载器
- `game/`：PVE / PVP / RTA 等核心玩法规则与 AI 逻辑
- `gm/`：本地 Web GM 管理控制台（内嵌纯前端静态页面）
- `pb/` & `proto/`：Protobuf 协议定义与编解码实现
- `skilltext/`：技能文本解析辅助
- `logging/`：日志切分与内存回收调度
- `cmd/dbmaintain/`：存档数据库维护命令行工具
- `android_jni.go` / `android_jni.c`：可选的 Android 进程内 JNI 封装

## 构建方法

要求 Go 版本与 [go.mod](go.mod) 一致（纯 Go 依赖，`modernc.org/sqlite` 无需 CGO）：

```bash
# 编译检查全部包
CGO_ENABLED=0 go build ./...

# 构建独立可执行文件
CGO_ENABLED=0 go build -o agf-server .

# 运行内置零数据单元测试
go test ./config ./storage ./gm ./pb
```

> 如需构建 Android 共享库（`.so`），需另外配置 Android NDK 工具链并通过 CGO 编译 `android_jni.go` / `android_jni.c`。

## 运行与自备数据目录（BYOD）

本仓库已剥离所有游戏静态配表与提取数据，运行时请将您自备的配表放在以下目录（可通过 `AGF_DATA_DIR` / `AGF_CONFIG_DIR` 覆盖）：

```text
<工作目录或可执行文件同级目录>/
├── data/
│   ├── config/
│   │   ├── *.json                      # 原始游戏配表 JSON
│   │   └── generated/                  # 外置衍生表（支持 .json 或 .json.gz）
│   │       ├── activity_full_tables.json(.gz)
│   │       ├── handbook_favor_voice.json(.gz)
│   │       ├── mothership_support_tables.json(.gz)
│   │       ├── shop_fashion_tables.json(.gz)
│   │       ├── story_drop_tables.json(.gz)
│   │       ├── systems_full_tables.json(.gz)
│   │       ├── item_domain_tables.json(.gz)
│   │       ├── profile_tables.json(.gz)
│   │       ├── gm_catalog_translations.json(.gz)
│   │       └── currency_catalog.json(.gz)
│   └── gm/
│       └── icons.zip                   # 可选：GM 控制台图标包
└── cdn/                                # 可选：客户端热更静态目录
```

当 `data/config/generated/` 下的某张表不存在时，服务端会按表名记录一次提示并自动回退为空表，不会因缺表 panic。

## 环境变量配置

可参考 [server.env.example](server.env.example) 在进程环境变量或 `.env` 启动脚本中设置：

| 变量名 | 默认值 | 说明 |
|---|---|---|
| `AGF_HTTP_ADDR` | `:40080` | HTTP 业务与热更网关监听地址 |
| `AGF_TCP_ADDR` | `:40007` | TCP 战斗 / 聊天 / RTA 监听地址 |
| `AGF_PUBLIC_HOST` | `10.0.2.2:40080` | 对外通告的 HTTP 主机与端口 |
| `AGF_TCP_HOST` | 跟随 HTTP 请求或 `10.0.2.2` | 对外通告的 TCP 主机 |
| `AGF_TCP_PORT` | 跟随 `AGF_TCP_ADDR` | 对外通告的 TCP 端口 |
| `AGF_DATA_DIR` | `./data` | 运行时存档与数据根目录 |
| `AGF_CONFIG_DIR` | `<AGF_DATA_DIR>/config` | 配表目录（覆盖默认探测路径） |
| `AGF_CDN_DIR` | `./cdn` | 客户端热更资源目录 |
| `AGF_GM_ADDR` | `127.0.0.1:40090` | GM Web 控制台监听地址 |
| `AGF_ENABLE_ADB_BRIDGE` | `0` | 是否启用 ADB logcat 桥接（`1` 开启） |

> **安全提示**：GM 控制台默认仅绑定本机回环地址 `127.0.0.1:40090`，首次登录会要求设置管理密码。请勿在未配置反向代理鉴权的情况下将 GM 端口直接暴露到公网（`AGF_GM_ALLOW_LAN=1`）。

## 开源协议

本项目依据 [GNU General Public License v3.0 (GPL-3.0)](LICENSE) 发布。若您分发基于本项目的修改版源代码或编译产物，必须同样在 GPL-3.0 协议下公开对应的完整源代码。
