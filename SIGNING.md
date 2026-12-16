# Lumina 代码签名与安装包说明

## 1. 当前已生成的本地测试签名

当前机器没有商业代码签名证书，因此已生成一个**自签名代码签名证书**并完成签名：

- 证书主题：`CN=Lumina Local Test Signing, O=Lumina`
- 指纹：`DF405BC10AB722F6A2B074B688EF3C70B0A43F7A`
- 位置：`Cert:\CurrentUser\My`（私钥保留在 Windows 证书存储，未导出到仓库）
- 公钥证书：`dist\lumina-local-codesign.cer`
- 有效期：至 2029-12-16

已签名的文件：

- `bin\Lumina.exe`
- `dist\Lumina-Setup.exe`

签名使用 SHA-256 和 DigiCert 时间戳。

> 注意：自签名证书只能证明“文件签了名且签名后未被修改”。其他电脑没有该证书的根信任，因此 Windows 仍会显示“未知发布者 / Unknown publisher”，SmartScreen 也可能提示。这不是可公开发布的受信任签名。

### 本机临时信任（可选）

仅在本机测试时，可以让 Windows 将它视为受信任签名（需要当前用户权限）：

```powershell
Import-Certificate -FilePath dist\lumina-local-codesign.cer -CertStoreLocation Cert:\CurrentUser\Root
Import-Certificate -FilePath dist\lumina-local-codesign.cer -CertStoreLocation Cert:\CurrentUser\TrustedPublisher
```

删除测试证书（不再需要时）：

```powershell
Remove-Item Cert:\CurrentUser\My\DF405BC10AB722F6A2B074B688EF3C70B0A43F7A
Remove-Item Cert:\CurrentUser\Root\DF405BC10AB722F6A2B074B688EF3C70B0A43F7A -ErrorAction SilentlyContinue
Remove-Item Cert:\CurrentUser\TrustedPublisher\DF405BC10AB722F6A2B074B688EF3C70B0A43F7A -ErrorAction SilentlyContinue
```

## 2. 正式发布如何获得受信任签名

受信任的代码签名证书不能自动“申请即得”：证书颁发机构（CA）必须完成**实名/企业认证**、**付费**，并且按 CA/B Forum 要求，私钥通常保存在**硬件 Token / HSM / 云端签名服务**中，不能只靠一段脚本凭空生成。

常见可选路径：

1. **购买 OV/EV 代码签名证书**（DigiCert、Sectigo、GlobalSign、SSL.com、Certum 等）
   - OV：身份验证通过后即可签发；EV 审核更严格，SmartScreen 信誉积累通常更快。
   - 按 CA 要求完成个人/企业身份验证与付款，收到硬件 Token 或云签名账号后即可使用。
2. **Azure Trusted Signing（微软云签名）**
   - 需要 Azure 订阅并完成身份验证，支持在 CI/本地用 `signtool` 或 Azure 接口签名。
3. **SignPath Foundation（开源项目免费签名）**
   - 面向符合条件的开源项目，需要在官网提交项目申请并通过审核；审核通过后接入 GitHub Actions 签名。
4. **Certum / 其他提供开源或云端签名的 CA**
   - 具体资格、价格和地区政策以 CA 当前官网为准，通常也需要身份证明。

### 拿到正式证书后如何签名

仓库已内置脚本 `build-signed.ps1` / `sign.ps1`：

```powershell
# 证书已安装到 Windows 证书存储（CurrentUser\My 或 LocalMachine\My）
.\build-signed.ps1 -Thumbprint <证书指纹>

# 或使用 PFX 文件（注意：不要把 PFX 提交到 Git；.gitignore 已忽略 *.pfx/*.p12）
.\build-signed.ps1 -PfxPath .\certs\lumina-codesign.pfx -PfxPassword '<密码>'

# 只签名已有文件
.\sign.ps1 -Files bin\Lumina.exe,dist\Lumina-Setup.exe -Thumbprint <证书指纹>
```

`build-signed.ps1` 的流程是：

1. `build.ps1` 构建 `bin\Lumina.exe`
2. 先对 `bin\Lumina.exe` 签名
3. `build-installer.ps1` 把已签名的 `Lumina.exe` 打入安装包
4. 对 `dist\Lumina-Setup.exe` 签名
5. 用 `Get-AuthenticodeSignature` 校验两个文件

如果本机安装了 Windows SDK 的 `signtool.exe`，脚本会自动优先使用 `signtool`（支持硬件 Token/云签名 / CSP）；否则回退到 PowerShell 的 `Set-AuthenticodeSignature`。

验证签名状态：

```powershell
Get-AuthenticodeSignature .\bin\Lumina.exe
Get-AuthenticodeSignature .\dist\Lumina-Setup.exe
```

正式证书签名的文件应显示 `Status: Valid`；自签名证书在未安装根证书的机器上会显示 `UnknownError`（证书链不受信任），但签名本身有效。
