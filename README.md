# open-pdf

基于 [pdfcpu](https://github.com/pdfcpu/pdfcpu) 的 PDF 工具箱服务：**Go 后端 + Vue 3 Web 界面**，一个容器即可部署，提供合并、分割、压缩、水印、旋转、加密等常用 PDF 操作的 REST API。

- PDF 处理为纯 Go 实现，不依赖 LibreOffice / ImageMagick / Python。本机直打可选用系统打印服务。
- 自带 Web 界面（Vue 3 构建，嵌入二进制，离线可用）
- 单文件 + 单容器部署，支持 amd64 / arm64 / armv6 / armv7（覆盖树莓派全系列）
- 完整 REST API，可独立于界面集成到你的系统

## 功能

| 功能 | 说明 |
| --- | --- |
| 合并 | 多个 PDF 按顺序合并；PDF 与图片（PNG/JPG/WebP/TIFF）混合合并为一个 PDF，图片自动转为 A4 页面 |
| 双面打印 | 先选打印机，按设备能力一次双面打印或分两遍单面打印，支持预览、翻纸指引和 4 页数字测试 |
| 分割 | 每页一个文件 / 每 N 页一个文件 / 自定义页码范围（`1-3,5,8-`）；多结果自动打包 ZIP |
| 压缩 | 无损结构优化：对象流 / xref 流压缩、重复内容流去重 |
| 水印 | 文字水印（透明度、旋转、字号、颜色、方向、位置、指定页码）与图片水印 |
| 旋转 | 按 90° 整数倍旋转全部或指定页面 |
| 页码 | 给没有页码的 PDF 加页脚 / 页眉，支持自定义格式、位置、字号、边距、起始页码与首页跳过，中文渲染内嵌 Noto Sans SC |
| 信息 | 页数、PDF 版本、页面尺寸、元数据、加密 / 水印 / 书签状态 |
| 加密 / 解密 | AES-128 / AES-256 口令保护与解除 |
| Markdown 转 PDF | 本地上传 / 粘贴文本 / 文件链接三种输入，页内实时预览；标题、列表、表格、代码块、引用、链接、图片，内嵌 Noto Sans SC 中文字体，子集化后文档仅几十 KB |

## 快速开始

### Docker（推荐）

```bash
docker build -t open-pdf:dev .
docker run --rm -p 8080:8080 --tmpfs /tmp open-pdf:dev
```

浏览器打开 <http://localhost:8080/> 即可使用 Web 界面。

或使用 compose：

```bash
docker compose up -d --build
```

### 源码运行

```bash
make build   # 需要先安装 Go 1.27+
./bin/open-pdf
```

源码运行时默认会在服务就绪后打开系统浏览器。可以用命令行开关关闭这项行为：

```bash
./bin/open-pdf -open-browser=false
```

在无图形界面、容器或找不到浏览器启动程序的环境中，服务仍会正常启动，自动打开失败只会记录提示。

重新构建前端（改动 `web/` 后）：`make web`（需要 Node 20+）。

也可以直接从 [GitHub Releases](https://github.com/linuxsuren/open-pdf/releases) 下载对应平台的
二进制（linux × amd64/arm64/armv6/armv7、darwin × amd64/arm64、windows/amd64，发布时由 CI
自动构建并附带 sha256 校验）。

树莓派选择：Pi 1 / Zero 用 `armv6`；Pi 2 及 32 位 Pi 3/4/5 用 `armv7`；64 位 Pi 3/4/5 用 `arm64`。

## Web 界面

界面提供全部功能的操作面板：拖拽上传、文件排序、压缩前后体积对比、
PDF 信息卡片、API 令牌配置（右上角「接入令牌」，保存在浏览器本地）。

### 双面打印

在 macOS 或 Linux 本机运行二进制，用 `localhost` 或回环地址访问。先在系统中添加打印机，并确认可使用 CUPS 的 `lpstat`、`lpoptions` 和 `lp`。**先选打印机**，再添加 PDF 或使用 4 页数字测试。选文件、改设置和预览都不会送印。

- **设备支持自动双面**：选装订边，点击「打印双面」，一次提交给选定的打印机。
- **设备只有单面能力或无法确认自动双面**：点击「打印正面」，等出纸完成，按提示整叠放回，再点「已翻纸，打印背面」。单页只印一次。不需要下载、解压或手动指定奇偶页。无法识别出纸面或顺序时，先用测试页校准。
- **远程访问、Docker、Windows 或找不到可用队列**：普通网页不能读取客户端的打印机列表，改为调起浏览器打印窗口。分两遍时请在两个窗口选择同一台打印机，均使用单面、每张一页，不要额外勾选逆序。

系统接受任务不代表已出纸。若提示超时或结果不确定，请先检查系统打印队列，避免重复打印。

开发模式（前端热更新，代理到本地 8080 后端）：

```bash
./bin/open-pdf &          # 后端
cd web && npm install && npm run dev   # 前端 http://localhost:5173
```

## REST API

文件上传使用 `POST multipart/form-data`，返回结果文件（`application/pdf` 或 `application/zip`）或 JSON。错误统一为：

```json
{ "error": { "code": "invalid_pdf", "message": "..." } }
```

| 状态码 | 含义 |
| --- | --- |
| 400 | 缺少参数 / 请求格式错误 |
| 401 | 未携带或错误的 Bearer Token（启用鉴权时） |
| 403 | 不允许访问本机打印服务 |
| 405 | HTTP 方法错误 |
| 413 | 超出上传体积 / 文件数量限制 |
| 415 | 不支持的文件类型 |
| 422 | PDF 无效 / 页码范围错误等 |

### POST /api/v1/merge — 合并

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `files` | file（可多个） | PDF 或图片，按上传顺序合并 |
| `output` | string（可选） | 输出文件名，默认 `merged.pdf` |

```bash
curl -o merged.pdf -F files=@a.pdf -F files=@b.pdf -F files=@photo.png \
  http://localhost:8080/api/v1/merge
```

### GET /api/v1/printers — 查询本机打印机

设备查询和送印仅限本机同源，均需 `X-Open-PDF-Print: 1`，仍遵守已配置的令牌鉴权。返回 `available` 和 `printers`。设备字段为 `id`、`name`、`duplex`（`auto` / `manual` / `unknown`），可选 `bindings`、`face`、`order`。非本机、服务不可用或无队列时返回 `{"available":false,"printers":[]}`。不会向远程客户端提供服务端的设备名。

```bash
curl -H 'X-Open-PDF-Print: 1' http://localhost:8080/api/v1/printers
```

### POST /api/v1/print/submit — 将一份 PDF 送入系统队列

**有实际打印副作用。** 必须携带与本机页面完全一致的 `Origin` 及上述请求头。`file` 为本遍预览的 PDF，`printer_id` 为系统返回的队列 ID，`pass` 为 `duplex`、`front`、`back` 或 `single`，`binding` 为 `long` 或 `short`。服务端会重新检查目标队列，不接受自定义命令、地址或文件路径。成功返回 `202 {"status":"queued"}`，不代表纸张已印出。每次只投递一遍，临时 PDF 在请求结束时清理，不自动重试。

### POST /api/v1/print/duplex — 双面打印准备

此接口仅生成文件，不提交打印。Web 界面根据所选设备填写下列字段，在内存中取得每一遍的预览 PDF；程序调用方仍可独立使用原文件接口。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `files` | file（可多个） | 仅 PDF，按上传顺序连续合并，文件之间不补白 |
| `mode` | string | `auto` 默认，返回一个 PDF；`manual` 返回翻纸套件 ZIP |
| `fill_blank` | string | `auto` 默认，总页数为奇数时在末尾补一页同尺寸空白；`never` 不补 |
| `face` | string | 第一遍出纸时印刷面朝 `down` 下方（默认）或 `up` 上方 |
| `order` | string | 第一遍实际出纸顺序，`forward` 首页先出（默认），`reverse` 末页先出，已包含驱动的影响 |
| `binding` | string | `long` 长边翻页（默认）或 `short` 短边翻页；用于放纸指引，不旋转 PDF |

```bash
curl -o duplex.pdf -F files=@a.pdf -F files=@b.pdf http://localhost:8080/api/v1/print/duplex
curl -o duplex.zip -F files=@a.pdf -F mode=manual -F face=up -F order=reverse \
  -F binding=short http://localhost:8080/api/v1/print/duplex
```

手动套件含 `奇数页.pdf`、`偶数页.pdf` 和 `instructions.json`，其中 `steps` 给出完整离线步骤，`refeed` 只包含两次打印之间的放纸提示。手动模式只有一页时，无需补白或翻纸，套件省略偶数页文件。

以 5 页为例，第一遍始终打印 1、3、5。下表假定纸盒从顶部取纸、打印朝上的一面，且第二遍按偶数页文件的顺序实际送印：

| 第一遍印刷面 | 首页先出时的偶数页文件 | 末页先出时的偶数页文件 | 放回方式 |
| --- | --- | --- | --- |
| 朝下 | 空白、4、2 | 2、4、空白 | 空白面朝上，整叠保持原序 |
| 朝上 | 2、4、空白 | 空白、4、2 | 沿装订边整叠翻面一次，空白面朝上 |

两遍均选单面、每张一页，勿额外开启逆序。**补白时关闭「跳过空白页」；不补白时先抽出印有第 5 页的纸，打完再放回文末。** 核对指引中的第二遍首张进纸页码。若驱动强制逆序或纸盒取纸方向不同，请先用测试页校准。

### POST /api/v1/print/test — 双面打印测试页

无需请求体。返回 4 页 A4 PDF，每页只印一个数字：1、2 在左上角，3、4 在右上角。手动翻纸时，将它作为 `files` 传给上一接口。按所选装订方式翻开（长边像翻书，短边像翻台历），**1 的背面应是 2，3 的背面应是 4，数字都应正立。** 若背面倒置，检查放回纸盒时的页顶方向，不要再额外旋转 PDF。

```bash
curl -X POST -o test.pdf http://localhost:8080/api/v1/print/test
curl -F files=@test.pdf -F mode=manual -o test.zip http://localhost:8080/api/v1/print/duplex
```

### POST /api/v1/split — 分割

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `file` | file | 待分割的 PDF |
| `mode` | string | `burst`（默认，每页一文件）/ `span` / `ranges` |
| `span` | int | `mode=span` 时每份页数 |
| `ranges` | string | `mode=ranges` 时的范围，如 `1-3,5,8-`（支持开区间） |

```bash
# 每页一个文件，多文件返回 ZIP
curl -o split.zip -F file=@doc.pdf http://localhost:8080/api/v1/split

# 自定义范围（返回单个 PDF）
curl -o part.pdf -F file=@doc.pdf -F mode=ranges -F ranges=2-5 \
  http://localhost:8080/api/v1/split
```

### POST /api/v1/compress — 压缩

```bash
curl -o small.pdf -F file=@big.pdf http://localhost:8080/api/v1/compress
```

### POST /api/v1/watermark — 水印

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `file` | file | 目标 PDF |
| `type` | string | `text`（默认）/ `image` |
| `text` | string | 水印文字（`type=text` 必填） |
| `image` | file | 水印图片（`type=image` 必填，PNG/JPG 等） |
| `pages` | string | 作用页码，如 `1-3,5`，默认全部 |
| `opacity` | float | 透明度 (0,1]，建议 0.2 ~ 0.5 |
| `rotation` | float | 旋转角度 |
| `fontsize` | float | 字号（pt） |
| `color` | string | `#RRGGBB` 或颜色名（gray/red/...） |
| `position` | string | `c`/`tl`/`tr`/`bl`/`br` 等锚点 |
| `diagonal` | int | 1 斜向↗（默认）/ 2 斜向↘ / 3 水平 |
| `on_top` | bool | 是否覆盖在内容之上（默认垫在内容下） |

```bash
curl -o wm.pdf -F file=@doc.pdf -F text='机密 CONFIDENTIAL' \
  -F opacity=0.3 -F fontsize=48 -F color=#FF0000 \
  http://localhost:8080/api/v1/watermark
```

### POST /api/v1/rotate — 旋转

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `file` | file | 目标 PDF |
| `angle` | int | 必填，±90 / ±180 / ±270（逆时针为正） |
| `pages` | string | 作用页码，默认全部 |

```bash
curl -o rot.pdf -F file=@doc.pdf -F angle=90 http://localhost:8080/api/v1/rotate
```

### POST /api/v1/page-numbers — 加页码

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `file` | file | 目标 PDF |
| `format` | string | 页码格式，`{p}` 当前页码、`{P}` 总页数，默认 `第 {p} 页，共 {P} 页` |
| `position` | string | `bc` 默认（页脚居中）/ `bl` / `br` / `tc` / `tl` / `tr`（页眉） |
| `font_size` | float | 字号磅，默认 10（6-36） |
| `margin` | float | 距页边毫米，默认 8（0-40） |
| `start_at` | int | 首个页码的数字，默认 1（适合节选文档） |
| `skip_first` | bool | 首页不显示页码（封面） |

```bash
curl -o numbered.pdf -F file=@doc.pdf -F 'format={p} / {P}' \
  -F position=br -F skip_first=true http://localhost:8080/api/v1/page-numbers
```

### POST /api/v1/info — 信息（JSON）

```bash
curl -F file=@doc.pdf http://localhost:8080/api/v1/info
```

### POST /api/v1/encrypt — 加密

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `file` | file | 目标 PDF |
| `password` | string | 打开密码（必填） |
| `owner` | string | 所有者密码（可选，默认同打开密码） |
| `key_length` | int | `256`（默认）/ `128` |

```bash
curl -o enc.pdf -F file=@doc.pdf -F password=s3cret \
  http://localhost:8080/api/v1/encrypt
```

### POST /api/v1/decrypt — 解密

```bash
curl -o dec.pdf -F file=@enc.pdf -F password=s3cret \
  http://localhost:8080/api/v1/decrypt
```

### POST /api/v1/markdown — Markdown 转 PDF

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `file` | file | `.md` 文档，与 `text` / `url` 三选一，文件优先 |
| `text` | string | Markdown 文本内容，优先级高于 `url` |
| `url` | string | Markdown 文件的 `http(s)` 链接，由服务端下载（20 秒超时、8 MB 上限） |
| file 任意字段名 | file | 引用的图片资源，按文件名匹配 `![](shot.png)` |
| `page_size` | string | `a4` 默认 / `a3` / `a5` / `letter` / `legal` |
| `orientation` | string | `portrait` 默认 / `landscape` |
| `margin` | float | 页边距毫米，默认 18 |
| `font_size` | float | 正文字号磅，默认 11 |
| `output` | string | 下载文件名，默认取自文档名或链接路径 |

支持 CommonMark 与 GFM 表格 / 删除线；内嵌 Noto Sans SC（OFL 1.1），字体子集化后输出通常只有几十 KB；链接可点击，图片缺失时以占位文字降级。

```bash
# 文本直转
curl -o doc.pdf -F text='# 你好
正文支持 **加粗** 与 [链接](https://github.com/LinuxSuRen/open-pdf)' \
  http://localhost:8080/api/v1/markdown

# 上传 .md 并内嵌图片
curl -o doc.pdf -F file=@README.md -F asset=@screenshot.png \
  http://localhost:8080/api/v1/markdown

# 从链接转换（服务端下载）
curl -o doc.pdf -F url=https://example.com/README.md \
  http://localhost:8080/api/v1/markdown
```

### 元端点

- `GET /healthz` — 健康检查（始终无需鉴权，供容器探针使用）
- `GET /api/v1/version` — 版本信息
- `GET /api` — 端点列表

## 配置

服务配置可通过环境变量设置，均有默认值。

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `OPEN_PDF_ADDR` | `:8080` | 监听地址 |
| `OPEN_PDF_PORT_DRIFT` | `true` | 端口漂移：端口被占用时自动尝试后续端口（最多 20 个）并输出漂移日志；`false` 时端口被占直接启动失败 |
| `OPEN_PDF_OPEN_BROWSER` | `true` | 服务就绪后自动打开浏览器；`false` 关闭。命令行 `-open-browser` 显式传入时优先。无图形界面或容器环境自动跳过 |
| `OPEN_PDF_API_TOKEN` | 空 | 设置后 API 需要 `Authorization: Bearer <token>`（`/healthz` 除外） |
| `OPEN_PDF_MAX_UPLOAD_MB` | `512` | 单请求体积上限（MB） |
| `OPEN_PDF_MAX_FILES` | `20` | 单请求文件数上限 |
| `OPEN_PDF_CORS_ORIGINS` | `*` | 允许的跨域来源，逗号分隔 |
| `OPEN_PDF_TMP_DIR` | 系统临时目录 | 请求级暂存目录 |
| `OPEN_PDF_READ_TIMEOUT_SEC` | `300` | 读请求（含上传）超时 |
| `OPEN_PDF_WRITE_TIMEOUT_SEC` | `300` | 写响应超时 |
| `OPEN_PDF_IDLE_TIMEOUT_SEC` | `120` | Keep-alive 超时 |
| `OPEN_PDF_SHUTDOWN_TIMEOUT_SEC` | `20` | 优雅退出超时 |
| `OPEN_PDF_LOG_JSON` | `false` | 结构化 JSON 日志 |
| `HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY` | 空 | 标准代理环境变量，服务端拉取 `url` 链接时生效；服务所在网络无法直连外网（如 `raw.githubusercontent.com` 被拦截）时配置，例如 `HTTPS_PROXY=http://127.0.0.1:7890` |

## 容器部署

镜像为三阶段构建（Node 构建前端 → Go 静态编译 → `scratch` 运行层），
最终镜像只包含一个静态二进制 + 可写的 `/tmp`，以非 root（UID 65534）运行，
内置 Docker 健康检查（`open-pdf -self-check`，无需 wget/curl）。

Release 发布时 CI 自动构建多架构镜像并推送 GHCR（与二进制同版本同源）：

```bash
docker run --rm -p 8080:8080 --tmpfs /tmp ghcr.io/linuxsuren/open-pdf:latest
```

标签规则：`latest`（最新正式版）、`v0.0.2` / `0.0.2` / `0.0`（语义化版本）、
`sha-xxxxxxx`（按提交）、`master`（主干最新）。首次推送后请在 GitHub
Packages 设置中将 `open-pdf` 包设为公开。

国内网络环境可覆盖基础镜像与 Go 模块代理：

```bash
docker build \
  --build-arg GO_IMAGE=docker.1ms.run/library/golang:1.27-alpine \
  --build-arg NODE_IMAGE=docker.1ms.run/library/node:22-alpine \
  --build-arg GOPROXY=https://goproxy.io,direct \
  -t open-pdf:dev .
```

多架构构建：

```bash
docker buildx build --platform linux/amd64,linux/arm64,linux/arm/v7 \
  -t yourrepo/open-pdf:latest --push .
```

生产建议：

- 通过反向代理限制公网访问并配置 TLS
- 设置 `OPEN_PDF_API_TOKEN`
- 按需调低 `OPEN_PDF_MAX_UPLOAD_MB` 与 `OPEN_PDF_MAX_FILES`
- 保持 `read_only` + `tmpfs /tmp` 的加固配置（见 docker-compose.yml）

## 开发

```bash
make test       # 全部测试
make test-race  # race 检测
make lint       # go vet + gofmt
make fixtures   # 生成示例 PDF/图片到 build/fixtures
```

项目结构：

```
cmd/open-pdf/       服务入口（启动、优雅退出、-self-check）
cmd/mkfixtures/     示例文件生成器
internal/config/    环境变量配置
internal/pdfops/    PDF 操作层（pdfcpu 封装）
internal/httpapi/   REST 路由、中间件、multipart 处理
internal/testutil/  测试夹具（最小 PDF 生成器、图片生成）
web/                Vue 3 前端（构建产物嵌入二进制）
```

## 许可证

[Apache-2.0](LICENSE)。底层 PDF 引擎为 [pdfcpu](https://github.com/pdfcpu/pdfcpu)（Apache-2.0）。手动翻纸套件预览按需加载 [zip.js](https://github.com/gildas-lormeau/zip.js)，前端依赖的[许可声明](web/dist/assets/licenses.md)随构建产物分发。
