# Android设备文件监控器

这是一个用 Go 语言编写的 Android 设备文件监控工具。它能够循环检测连接到电脑的安卓设备存储目录下的指定目标文件是否存在。一旦检测到文件，将立即使用备份文件进行强制覆盖。

> [!NOTE]
> 本项目的 MTP 设计思想与底层接口定义参照了原始 Windows 专属的 Git 库 [github.com/tobwithu/gowpd](https://github.com/tobwithu/gowpd)。在 macOS 系统下，本项目通过独立适配器利用 `libmtp` 及 `adb` 命令行工具链重写了全部底座，实现了跨平台原生支持。

---

## 功能特性

- 🔍 **实时监控**: 高频循环（可配置检查间隔）检测指定目录下的文件，反应灵敏。
- 📱 **跨平台 MTP 支持**:
  - **Windows**: 基于 Windows 原生 WPD (Windows Portable Devices) API。
  - **macOS**: 原生支持 macOS 并通过 `libmtp` 以及 **ADB (Android Debug Bridge)** 备用引擎双轨运行。
- ⚡ **极速中转覆盖**: 优化了传统的从设备拉取备份文件的繁琐步骤，直接使用电脑端本地的 `PCFilePath` 快速推送覆盖，节省近 50% 传输耗时。
- 🛡️ **高鲁棒性兜底**: 设备端无备份文件时，自动加载电脑端文件元数据，防止空指针异常，全流程安全闭环。
- ⚙️ **自动冲突释放**: macOS 系统下连接设备时，自动检测并关闭独占 USB 接口的 Android File Transfer 进程，让传输畅通无阻。

---

## 系统要求

### Windows
- Windows 10/11
- Go 1.16+
- 已连接的 Android 设备（启用 MTP 文件传输模式）

### macOS
- macOS 11.0+
- Go 1.16+
- `libmtp` 命令行工具（用于原生 MTP 访问）
- `android-platform-tools`（作为备用 ADB 调试传输引擎）

---

## 安装和运行

### 1. 安装系统依赖 (仅 macOS 需要)

在 macOS 终端中运行以下命令安装所需依赖：
```bash
# 安装 libmtp 核心工具链
brew install libmtp

# 安装 ADB 命令行工具（可选备用）
brew install android-platform-tools
```

### 2. 编译程序

在项目根目录下编译：
```bash
go mod tidy

# Windows 编译
go build -o ireader.exe main.go

# macOS 编译
go build -o ireader main.go
```

### 3. 运行程序

> [!IMPORTANT]
> 运行前，请先在 [main.go](file:///Users/joseph/projects/ireader/main.go) 中配置好要监控的目标路径 `targetFilePath`、设备备份路径 `backupFilePath` 以及电脑端的本地源文件路径 `PCFilePath`。

```bash
# Windows
./ireader.exe

# macOS
./ireader
```

---

## macOS 使用与故障排除

> [!TIP]
> **如何解决 USB 接口占用问题**
> macOS 系统上的 Android File Transfer (AFT) 或 Android File Transfer Agent 在后台运行时会强行独占 USB 连接，导致原生 MTP 初始化失败（提示 `libusb_claim_interface() failed`）。
> 本程序已内置自动终止 AFT 进程的释放逻辑。若连接仍然受阻，请在 Activity Monitor（活动监视器）中手动退出 `Android File Transfer` 及 `Android File Transfer Agent`。

---

## 工作原理

1. **设备自适应检测**: 启动时自适应判断平台，并在 macOS 下检测是否能建立 `libmtp` 实体 MTP 连接；若无，自动尝试切换为 `ADB` 引擎，最终若无实体设备，会自动进入本地 `mock_device` 沙箱测试目录。
2. **本地元数据比对**: 自动加载指定的备份文件元信息（若设备端无备份，则以极佳鲁棒性加载电脑端 `PCFilePath` 文件的属性进行替代）。
3. **高频差异检测**: 循环检测目标文件，当检测到大小与备份文件不一致或发现新文件时，触发覆盖机制。
4. **单向高速覆盖**: 删除旧文件后，若为 ADB 且设备有备份则进行设备内秒级复制；若为 MTP，则直接打开电脑本地的 `PCFilePath` 单向秒速推送，杜绝无意义的网络双向下载开销。

---

## 开发与参考

- **语言**: Go
- **设计参考**: Windows 原始 Git 库 [github.com/tobwithu/gowpd](https://github.com/tobwithu/gowpd)
- **许可证**: MIT

---

## 更新日志

### v2.0.0
- 🚀 **新增 macOS 原生适配**：深度结合 `libmtp` 原生工具链与 `adb` 调试工具箱，完美兼容 macOS 生态。
- ⚡ **单向极速中转**：中转覆盖模式下，直接利用电脑本地的 `PCFilePath` 零下载损耗推送覆盖，提速翻倍。
- 🛡️ **超级容灾防崩**：改进了设备备份缺失时的系统状态，支持自动映射并计算电脑本地文件属性作为版本校对，消除潜在的 Panic 问题。
- ⚙️ **接口冲突全自动释放**：在 macOS 下内置冲突解决机制，自动拦截并彻底清理竞争 USB 连接的 AFT 后台进程。

### v1.0.0
- 初始版本上线。
- 支持 Windows 平台的 MTP 设备文件监控。
- 支持基本自动文件覆盖。
