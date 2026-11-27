# pow-solver

DeepSeek 网页端 Proof-of-Work 求解器的独立 Go 实现，零外部依赖，可作为库复用，也可作为单二进制命令行工具分发。

## 支持的算法

| 算法 | 说明 |
| --- | --- |
| `DeepSeekHashV1` | DeepSeek 网页端使用的自定义哈希，输入为 `salt_expireAt_nonce` 的十进制拼接 |
| `sha256` | 通用 SHA-256 前缀碰撞，难度按前导零位数解释 |

`DeepSeekHashV1` 的哈希实现与 Python 参考实现逐字节对齐，测试中固定了 5 组向量与 4 组求解结果。

## 作为库使用

```go
import powsolver "powsolver"

nonce, err := powsolver.Solve(powsolver.Challenge{
	Algorithm:  "DeepSeekHashV1",
	Challenge:  "bfd36ac78ac9d4015a217fd5695eefffb4e557f79ce26d89caae95d190bcd47c",
	Salt:       "1712",
	Difficulty: 1,
	ExpireAt:   "1735689600",
})
```

`Challenge.Difficulty` 表示 nonce 的搜索上界（左闭右开），`Solve` 在 `[0, Difficulty)` 区间内多 goroutine 并行搜索并返回最小匹配 nonce。

返回值语义：

- 找到解：`(nonce, nil)`
- 搜索耗尽：`ErrSolveTimeout`
- 算法不支持：`ErrUnsupportedAlgorithm`

## 作为命令行工具使用

命令行模式从标准输入逐行读取 JSON 请求，逐行输出 JSON 响应，适合被其他语言进程通过管道调用。

```bash
echo '{"algorithm":"DeepSeekHashV1","challenge":"bfd3...","salt":"1712","difficulty":1,"expire_at":"1735689600"}' \
  | ./dist/pow-solver-darwin-arm64
```

成功响应：

```json
{"nonce":0}
```

失败响应：

```json
{"error":"pow solve timeout: no DeepSeekHashV1 answer within [0, 1) for challenge bfd3..."}
```

## 构建

```bash
./build.sh
```

脚本使用 `CGO_ENABLED=0` 静态交叉编译，产出六个目标平台：

- `darwin/arm64`、`darwin/amd64`
- `windows/amd64`、`windows/arm64`
- `linux/amd64`、`linux/arm64`

产物输出到 `dist/`，该目录已被 `.gitignore` 排除。

## 测试

```bash
go test ./...
go test -bench . -run '^$'
```

`TestRealDifficultyTiming` 会在真实难度（约 14 万次搜索）下测量耗时，可用于观察多核并行带来的加速比。

## 许可证

MIT，见 [LICENSE](./LICENSE)。