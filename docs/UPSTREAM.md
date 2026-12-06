# Provenance and acquisition

Upstream: https://github.com/kbl13350/KartSim
Reviewed main commit: ca6a07c4fe339ae5a246e22d3d402529b46de387
GitHub metadata reported license: null; no root LICENSE in inspected tree. README calls client/server source open source but identifies original assets as third-party copyrighted, and excludes recovered research sources. Do not assume public visibility grants redistribution. Ask upstream author for explicit permission for Android derivative code, and original rights holders for game assets. Keep evidence of permission here; separate source from asset rights.

Upstream dependencies documented: Node 22+, Go 1.26+, MySQL 8.4, Redis 7, Git LFS. mirror/p3553 resources are ~3.49 GiB; generated compatibility code may involve original bundles. LFS pointers alone are not playable assets.

Local checkout (outside this repository, Windows PowerShell; Git and Git LFS required):
```powershell
$env:GIT_LFS_SKIP_SMUDGE="1"
git clone https://github.com/kbl13350/KartSim.git KartSim-upstream
git -C KartSim-upstream checkout --detach ca6a07c4fe339ae5a246e22d3d402529b46de387
Remove-Item Env:GIT_LFS_SKIP_SMUDGE
git -C KartSim-upstream rev-parse HEAD
```
Only if authorized to acquire resources: `git -C KartSim-upstream lfs pull`. Do not push this checkout into KartSim_Mobile. Local development and use remain subject to applicable rights and terms.
