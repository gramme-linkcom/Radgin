# Makes the signing key for the right-click menu package, once.
#
#   powershell -ExecutionPolicy Bypass -File installer\shellext\new-key.ps1
#
# It creates a self-signed code-signing certificate "CN=Radgin" (10 years),
# and stores it with a random password as two GitHub repository secrets:
#   RADGIN_SIGN_PFX       the .pfx, base64
#   RADGIN_SIGN_PASSWORD  its password
# Nothing is left on this PC: the certificate is removed from the store and
# the files are deleted. Needs the GitHub CLI (gh), signed in.
$ErrorActionPreference = 'Stop'
if (-not (Get-Command gh -ErrorAction SilentlyContinue)) { throw 'gh (GitHub CLI) is needed' }
$cert = New-SelfSignedCertificate -Type CodeSigningCert -Subject 'CN=Radgin' -KeyUsage DigitalSignature `
    -KeyAlgorithm RSA -KeyLength 3072 -HashAlgorithm SHA256 -NotAfter (Get-Date).AddYears(10) `
    -CertStoreLocation Cert:\CurrentUser\My `
    -TextExtension @('2.5.29.37={text}1.3.6.1.5.5.7.3.3', '2.5.29.19={text}')
$bytes = New-Object byte[] 24
[Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
$pass = [Convert]::ToBase64String($bytes)
$tmp = Join-Path ([IO.Path]::GetTempPath()) ("radgin-key-" + [guid]::NewGuid() + '.pfx')
try {
    Export-PfxCertificate -Cert $cert -FilePath $tmp -Password (ConvertTo-SecureString $pass -AsPlainText -Force) | Out-Null
    [Convert]::ToBase64String([IO.File]::ReadAllBytes($tmp)) | gh secret set RADGIN_SIGN_PFX
    if ($LASTEXITCODE) { throw 'gh secret set failed' }
    $pass | gh secret set RADGIN_SIGN_PASSWORD
    if ($LASTEXITCODE) { throw 'gh secret set failed' }
    Write-Host 'Saved RADGIN_SIGN_PFX and RADGIN_SIGN_PASSWORD to the repository secrets.'
} finally {
    Remove-Item $tmp -ErrorAction SilentlyContinue
    Remove-Item ("Cert:\CurrentUser\My\" + $cert.Thumbprint) -DeleteKey -ErrorAction SilentlyContinue
}
