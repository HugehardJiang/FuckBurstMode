<p align="center">
  <img src="build/appicon.png" width="112" alt="FuckBurstMode Icon" />
</p>

<h1 align="center">FuckBurstMode</h1>

<p align="center">
  <strong>跨平台极速连拍选片器</strong> · 为体育与活动摄影打造 · 全程只读零误删 · RAW+JPG 自动捆绑
</p>

<p align="center">
  <a href="https://github.com/HugehardJiang/FuckBurstMode/releases"><img alt="Release" src="https://img.shields.io/github/v/release/HugehardJiang/FuckBurstMode?style=flat-square&color=10b981" /></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-MIT-zinc?style=flat-square" /></a>
  <img alt="Platform" src="https://img.shields.io/badge/platform-Windows%20%7C%20macOS%20%7C%20Linux-27272a?style=flat-square" />
</p>

---

## 为什么做这个工具？

拍完一场体育比赛或大型活动，面对几十组 20fps 连拍产生的几千张高度雷同照片，传统选片方式有两个痛点：
1. 在系统文件管理器里一张张打开预览再删除，速度慢且极易误删，很多人不得不先额外拷贝一整套几十 GB 的备份。
2. `RAW + JPG` 双格式拍摄时，筛选、淘汰与移动需要手动同步，极容易漏删或错配。

**FuckBurstMode** 将「**做决定**」与「**动文件**」彻底拆开：打开 SD 卡或照片文件夹后**全程只读零污染**，把连续高速连拍自动折叠成“连拍栈”，配合左手区位快捷键与 1:1 锁定焦点放大，几分钟内刷完整场活动，最后一步一键安全结算。

---

## 核心特性

- **免导入秒开 + 纯 Go 零 CGO 解析**：直接打开目录或拖拽文件夹即看，后台多核并发读取 EXIF 毫秒时间戳，**绝不把整个 RAW 读入内存**，按偏移直抽内嵌全尺寸 JPEG 预览字节流。
- **RAW + JPG 自动捆绑**：同名文件（忽略大小写）自动合并为单一逻辑照片，预览优先走 JPG，打标/评分/导出/移动同步生效。
- **自动连拍成组（Burst Stacking）**：根据毫秒时间间隔（默认 `0.65s`，可通过阻尼旋钮实时调整 `0.20s–3.00s`）与机身型号自动折叠连拍栈，支持随时在「连拍栈 / 平铺」间切换。
- **零延迟 60fps 切图管线**：Go 后端 512MB 字节预算 LRU 缓存 + 预测性预读窗口（`[-4, +14]`）+ Wails AssetServer `/media/` 原始 JPEG 二进制直通（绝不走 Base64）+ 前端预解码池。
- **1:1 锁定焦点放大 & 多图同步对比**：放大查看主体后切换同组下一张时**放大焦点纹丝不动**，一眼分清哪张眼睛/主体真正合焦；并排对比模式支持 2–4 张同步缩放平移。
- **无边框暗黑极简界面 & 内置新手互动教程**：自绘融合标题栏、窄屏响应式操作栏，首次启动自带 **3 组模拟体育连拍练习沙盒**，6 节聚光灯互动教程可随时跳过、退出或重开。
- **全程只读 + 无限步 Undo/Redo + 安全结算**：所有标记实时原子持久化在用户配置目录，绝不修改原图；最后提供三种安全结算模式：
  1. **仅提取入选（默认最安全）**：只把入选的 RAW+JPG 拷贝至目标目录（支持捆绑 / 分 `RAW/` 与 `JPG/` 子目录 / 仅 RAW / 仅 JPG），源目录与 SD 卡一动不动。
  2. **原地安全分流**：同盘原子移动到 `_Selected` / `_Rejected`（或仅清理淘汰到 `_Rejected`），**绝不执行永久物理删除**。
  3. **写入 `.xmp` 侧车文件**：兼容 Lightroom / Capture One 的星级与 Pick/Reject 旗标。

---

## 格式支持

| 品牌 / 类型 | 格式 | 说明 |
| --- | --- | --- |
| **Sony** | `.ARW` | TIFF LE/BE 内嵌预览偏移 + EXIF 毫秒时间 |
| **Canon** | `.CR2` / `.CR3` | CR2 StripOffsets + CR3 纯 Go ISOBMFF (`CMT1`/`CMT2`/`PRVW`/`mdat`) |
| **Nikon** | `.NEF` / `.NRW` | TIFF/SubIFDs 内嵌预览（含 Coolpix P950/P1000/P1100 `.NRW`） |
| **Fujifilm** | `.RAF` | `FUJIFILMCCD-RAW ` 原生容器偏移直抽 + 嵌入 JPEG EXIF / 缩略图解析 |
| **Panasonic Lumix** | `.RW2` | TIFF 变体 (`0x0055`) + `JpgFromRaw` (`0x002E`) 偏移直抽与 EXIF 合并 |
| **OM System / Olympus** | `.ORF` | TIFF 变体 (`0x4F52`/`0x5352`) + MakerNote `0x2020` 全尺寸预览与镜头信息 |
| **Pentax** | `.PEF` | 标准 TIFF LE/BE 内嵌预览 + EXIF 毫秒时间 |
| **Hasselblad** | `.3FR` | 标准 TIFF/EP 内嵌预览（自动跳过 CFA / SOF3 无损传感器流） |
| **Leica** | `.DNG` / `.RWL` | M/Q/SL 原生 `.DNG` + 便携机 `.RWL`（Panasonic 兼容规范） |
| **Phase One** | `.IIQ` | 标准 TIFF 内嵌预览（自动跳过 CFA / SOF3 无损传感器流） |
| **通用 RAW / 图片** | `.DNG` / `.JPG` / `.JPEG` | Ricoh GR / Sigma fp / DJI / Apple ProRAW 原生直通 + 自动配对捆绑 |

---

## 左手空间分区快捷键（`WASD` + `QER` + `ZXCV`）

| 功能区 | 按键 | 操作 |
| --- | --- | --- |
| **导航十字区** | `A` / `D` 或 `←` / `→` | 上一张 / 下一张（或鼠标滚轮） |
| | `W` / `S` 或 `↑` / `↓` | 上一组 / 下一组连拍栈 |
| | `Home` / `End` | 跳至首张 / 末张 |
| **选片与清栈** | `E` / `Q` / `R` | 入选 (Pick) / 淘汰 (Reject) / 清除标记 (Reset) |
| | `Space` | **留精弃废**并自动跳下一组 |
| | `Shift + Q` / `Shift + E` | 整组淘汰 / 整组入选 |
| **视图与检查** | `Z` | 1:1 锁定放大镜（单图与对比均支持） |
| | `X` / `C` / `V` | 并排同步对比 / 胶片接触表 / 连拍栈平铺切换 |
| | `F` / `Tab` | 仅看入选筛选（放大时先还原） / 收起展开侧栏 |
| **评分与系统** | `1–5` / `0` | 1–5 星评分 / 清除评分 |
| | `Ctrl+Z` / `Ctrl+Shift+Z` | 撤销 / 重做（无限步） |
| | `Ctrl+S`（或 `Ctrl+E`） / `?` | 打开安全结算面板 / 快捷键速查 |

---

## 下载与使用

前往 [Releases](https://github.com/HugehardJiang/FuckBurstMode/releases) 下载对应平台发行包：
- **Windows**：`FuckBurstMode-v*-windows-amd64.zip` 或便携单文件 `.exe`（依赖系统自带 WebView2，Win11 开箱即用）
- **macOS**（Universal）：由 GitHub Actions 在发布 tag 时自动构建
- **Linux**（amd64）：由 GitHub Actions 在发布 tag 时自动构建

---

## 本地开发与构建

环境要求：**Go 1.26+**、**Node.js 20+**、[Wails CLI v2](https://wails.io/docs/gettingstarted/installation)（Linux 还需 `libgtk-3-dev` 与 `libwebkit2gtk-4.1-dev`）。

```bash
# 1. 安装前端依赖
cd frontend && npm install && cd ..

# 2. 运行全部 Go 单元测试与端到端集成测试
go test -count=1 ./...

# 3. 开发热更新
wails dev

# 4. 生产构建（输出至 build/bin/）
wails build
```

重新生成桌面图标（`build/appicon.png` 与微软标准 DIB+PNG 混合 `build/windows/icon.ico`）：

```bash
go run ./cmd/genicon
```

---

## License

[MIT](LICENSE) © 2026 HugehardJiang
