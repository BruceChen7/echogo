# EchoGo

本地语音输入（macOS），参考 [robbin/echo](https://github.com/robbin/echo) 的功能与交互，用 [NSGo](https://github.com/nsgo-dev/nsgo) 重写。

- **识别**：默认自己拉起 `qwen3_asr_server`（SGLang-Omni 原生 MLX 运行时，Qwen3-ASR 1.7B 8bit，运行时装在 `~/Library/Application Support/EchoGo/runtime/bin`，不依赖 Voxt.app），走 `/v1/realtime` 流式预览（录音中逐字上屏）；停录后用 `/v1/audio/transcriptions` 对整段录音做最终识别，失败再回退实时会话结果。默认 Qwen3-ASR 路径在 Final 前会做 80Hz 高通、语音增益和限幅，检测不到人声时不发识别请求；超过约 65 秒的录音（60 秒切块 + 5 秒静音点搜索）会在静音点切块，整次 Final 超时按录音时长设置（60 秒 + 录音秒数），各块共享该预算。词典词条会作为识别上下文传入；识别结果末尾若疑似回显词典词，会不带词典重识别核验后再决定保留或删除。设置窗口可选择轻量 **TinyASR** 引擎（最多传 30 个词典词条，走内置流式 VAD；文件重试路径同样会跳过静音并做 DSP 前处理）；TinyASR 更适合英文/简单中文，中英混输会提示准确率下降，首次切换自动下载约 38 MB 中文模型
- **词典（单词本）**：`~/.config/echogo/dictionary.json` 保存分组、词条（正确写法 / 别名 / 上下文 / 权重 / 启停）、历史纠正建议；首次运行会把旧的 `vocab.txt` 自动迁移进来。词条作为 `final_prompt` / `prompt` 传给本地引擎，并以结构化术语表注入润色提示词（超过 30 条时只注入当前文本命中的词条）；别名会在润色前和输出前替换为正确写法，没有 LLM 也能生效。修改后下一次听写立即生效，无需重启；支持 CSV/TXT/JSON 导入和 CSV 导出
- **菜单栏**：按状态显示「开始听写 / 结束并粘贴 / 取消整理」；最近结果点一条即复制；「粘贴上次结果 ⌃⌥V」；词典分组切换、添加词条、打开词典；麦克风子菜单；辅助功能与本地识别异常时在菜单里提示并提供操作
- **历史窗口**：菜单「查看全部历史…」打开；识别失败保留录音可重试；编辑最终文本后，同音字词纠正会生成词典建议（非同音改写和纯数字修改会被过滤）；选中文字可「加入词典」
- **润色**：OpenAI 兼容 `/chat/completions`（默认 OpenCode Go：`https://opencode.ai/inference/go/openai/v1`，模型 `deepseek-v4.1-flash`，Key 读 `OPENCODE_API_KEY`；请求自动带 `x-opencode-session` 路由头）；默认所有长度的文本都会润色（旧配置里的 `minCharsToPolish: 4` 会自动迁移为 1）
- **粘贴**：purego 调 CGEvent 发送 ⌘V，保留原剪贴板（TransientType 标记），无辅助功能权限时退回复制
- **取消**：录音/处理期间全局 `Esc`（`cancelHotkey`）或面板「取消」按钮，丢弃本次录音、不粘贴也不写历史
- **UI**：菜单栏托盘 + 下拉菜单 + 面板 + 录音胶囊浮窗（`NoActivate` 不抢焦点）

## 依赖

- macOS 14+（Apple silicon），Go 1.27.5（mise）
- `make runtime` 安装 MLX 运行时（`qwen3_asr_server` + `libmlx.dylib` + `mlx.metallib` 等）到 `~/Library/Application Support/EchoGo/runtime/bin`；默认从已安装的 Voxt.app 拷贝一次，也可用 `VOXT_OMNI=<bin目录>` 指定来源。运行期不再依赖 Voxt.app
- `make tinyasr` 构建 TinyASR 可选组件（需要 Rust / cargo）并安装 `tinyasr-helper` 到 `~/Library/Application Support/EchoGo/tinyasr/bin`；中文模型 `zh.tzf` 与 `silero_vad.onnx` 放在 `~/Library/Application Support/EchoGo/tinyasr/models`，首次在设置里切换时自动下载
- Qwen3-ASR 1.7B (8bit) 模型快照放在 `~/Library/Application Support/EchoGo/models/` 或 `~/Library/Application Support/SGLang Omni/models/` 下的 `models--mlx-community--Qwen3-ASR-1.7B-8bit/snapshots/<rev>`

## 配置 `~/.config/echogo/config.json`

```json
{
  "asr": { "provider": "omni", "language": "zh" },
  "llm": { "enabled": true, "baseUrl": "https://opencode.ai/inference/go/openai/v1", "model": "deepseek-v4.1-flash", "apiKeyEnv": "OPENCODE_API_KEY", "disableThinking": true },
  "inputDevice": "",
  "hotkey": "alt+space",
  "cancelHotkey": "escape",
  "pasteLastHotkey": "ctrl+alt+v",
  "vocabPath": "~/.config/echogo/vocab.txt",
  "dictionaryPath": "~/.config/echogo/dictionary.json"
}
```

首次运行自动生成默认配置；首次启动词典时读取旧 `vocab.txt` 迁移生成 `dictionary.json`。运行时默认找 `~/Library/Application Support/EchoGo/runtime/bin/qwen3_asr_server`，模型默认找上述模型目录；可用 `asr.runtimeDir` / `asr.serverPath` / `asr.modelDir` 覆盖。

`asr.provider` 可选 `omni`（Qwen3-ASR，默认）或 `tinyasr`；通常在设置窗口里切换，不手工编辑。

API Key 解析顺序：`llm.apiKey`（配置文件）→ 进程环境变量（如 `OPENCODE_API_KEY`）→ `~/.config/echogo/env` 里的同名变量。Finder / Raycast 启动的 GUI 应用拿不到 shell export，所以推荐把 key 写进 `~/.config/echogo/env`（0600，每行 `KEY=VALUE`，可用 `export KEY=VALUE` 和 `#` 注释），配置文件里保持 `"apiKey": ""`。

## Makefile 命令

```sh
make deps        # mise install 装 go / nsgo
make runtime     # 安装 MLX 运行时到 ~/Library/Application Support/EchoGo/runtime/bin
make tinyasr     # 构建 TinyASR helper 到 ~/Library/Application Support/EchoGo/tinyasr/bin
make cert        # 首次生成并信任本地自签名签名证书 EchoGo Dev（避免每次重装都要重授辅助功能/麦克风）
make check       # nsgo vet
make test        # headless 单测
make real-test   # 真机跑一次 Qwen3-ASR 实时会话（REAL_WAV=...）
make build       # 打包 dist/EchoGo-0.1.0-macos_arm64/EchoGo.app
make deploy      # 编译并安装到 /Applications/EchoGo.app（注册 LaunchServices，Raycast 可搜）
make run         # 打开 /Applications/EchoGo.app
make restart     # deploy + run
make clean       # 清掉 dist 与 .nsgo
```


## 第三方组件与许可

TinyASR 及其模型文件使用 GPL-3.0-or-later 许可，仅作为可选识别组件安装；不在设置里选择 TinyASR 时不会加载该组件。

## 签名与权限

nsgo.yaml 的 `sign.identity` 固定用本地自签名证书 `EchoGo Dev`（`make cert` 幂等创建）。这样每次 `make deploy` 重建的 app 都有相同的 designated requirement，macOS 的辅助功能/麦克风授权不会因为 ad-hoc 签名变化而失效。首次使用这套签名构建时需要重新授权一次，之后 `make deploy` 覆盖安装无需再授权。
