# Changelog

## [1.1.1](https://github.com/mohamed-rekiba/cloudkit-cli/compare/v1.1.0...v1.1.1) (2026-12-20)


### Bug Fixes

* **release:** unquarantine ck before the cask runs it ([#17](https://github.com/mohamed-rekiba/cloudkit-cli/issues/17)) ([8472fa4](https://github.com/mohamed-rekiba/cloudkit-cli/commit/8472fa484e5f9c78ccfbdf4fd5dd1e138871b0bd))

## [1.1.0](https://github.com/mohamed-rekiba/cloudkit-cli/compare/v1.0.1...v1.1.0) (2026-12-20)


### Features

* **explain:** print the native command with --explain ([#14](https://github.com/mohamed-rekiba/cloudkit-cli/issues/14)) ([dfbba81](https://github.com/mohamed-rekiba/cloudkit-cli/commit/dfbba8112f52d42e9aa2e4283fd0dcf0fe1ff58e))

## [1.0.1](https://github.com/mohamed-rekiba/cloudkit-cli/compare/v1.0.0...v1.0.1) (2026-12-20)


### Bug Fixes

* **release:** read the tap token with .Env in the cask ([#12](https://github.com/mohamed-rekiba/cloudkit-cli/issues/12)) ([3dcfc80](https://github.com/mohamed-rekiba/cloudkit-cli/commit/3dcfc808a9a9bf7a410b1904c82f4689b5258edf))

## 1.0.0 (2026-12-20)


### Features

* add 'ls' command to GCE service for listing instances ([ac7078b](https://github.com/mohamed-rekiba/cloudkit-cli/commit/ac7078bcb7fcf1a485856c4cead8a6850d8f0089))
* add AWS credentials expiration check to session management ([4550bc8](https://github.com/mohamed-rekiba/cloudkit-cli/commit/4550bc8ade3332d5e626a7d81891cbdd0c458b59))
* add chained profile detection and single-profile auto-select ([a423289](https://github.com/mohamed-rekiba/cloudkit-cli/commit/a423289e844871a82ed0e9ec7faf82d6561e3672))
* add EC2 instance management commands ([6dc5370](https://github.com/mohamed-rekiba/cloudkit-cli/commit/6dc53706557974ba78259a3cb508651f0b1635a4))
* add ECS CLI functions for managing clusters, services, and tasks ([3a946e9](https://github.com/mohamed-rekiba/cloudkit-cli/commit/3a946e9c5aeb8a087449ec2a61b7b6aeb0b9067e))
* add exec-running command to execute commands in the first running ECS task ([6821124](https://github.com/mohamed-rekiba/cloudkit-cli/commit/6821124127581d815b0895729bd4c42df468c580))
* add file upload functionality to EC2 instances via SSM port forwarding ([d04e738](https://github.com/mohamed-rekiba/cloudkit-cli/commit/d04e73819efb5e77091311b2510ac2f2610522f1))
* add GCloud session management functionality ([ac1230d](https://github.com/mohamed-rekiba/cloudkit-cli/commit/ac1230d7fa7ec671e75c657d0375a649fb8c5d4b))
* add GCloud session management functionality ([1e87249](https://github.com/mohamed-rekiba/cloudkit-cli/commit/1e87249d6e03286d6425c2247b234380d07515a3))
* **ci:** add quality and safety net ([a7ed271](https://github.com/mohamed-rekiba/cloudkit-cli/commit/a7ed271f6c3b2a4f5afc4264ead5050818d992a3))
* **cli:** rewrite Cloud Kit as one Go binary, ck ([#8](https://github.com/mohamed-rekiba/cloudkit-cli/issues/8)) ([caa814a](https://github.com/mohamed-rekiba/cloudkit-cli/commit/caa814aaf4a75f233673363ce22f09f64c0047ef))
* **ec2:** add sync command for rsync over SSM ([f5e6d00](https://github.com/mohamed-rekiba/cloudkit-cli/commit/f5e6d001a8d1bcbb71366fa2c7480208523cdb06))
* **ec2:** add tunnel command for reverse SSH tunnels over SSM ([0b51424](https://github.com/mohamed-rekiba/cloudkit-cli/commit/0b5142469fb9173d60204517f51d114d47894509))
* enhance port-forward to support both EC2 and remote host forwarding ([34747af](https://github.com/mohamed-rekiba/cloudkit-cli/commit/34747afe83a0a32a27be13c093117df0d65de984))
* feat(session): enhance AWS authentication with expiry warnings, logout, and multi-shell support ([ed0383c](https://github.com/mohamed-rekiba/cloudkit-cli/commit/ed0383cb93ab1e373349203e0b9c5228a233d60f))
* fix: resolve all shellcheck warnings across shell scripts ([1c87d54](https://github.com/mohamed-rekiba/cloudkit-cli/commit/1c87d54fc3c4d3a970008749e6f278f35a5bbd30))
* initial commit ([008d0f6](https://github.com/mohamed-rekiba/cloudkit-cli/commit/008d0f637885e67b019b18adb7ac03110bad4962))
* update port-forward command usage and parameters for AWS SSM session ([64c63a0](https://github.com/mohamed-rekiba/cloudkit-cli/commit/64c63a03d99c64478d44442a3b3b1a37701970c2))


### Bug Fixes

* **ec2:** stop stale sessions from blocking the tunnel port ([817cfa5](https://github.com/mohamed-rekiba/cloudkit-cli/commit/817cfa5df2a87a9375ad6a67cc554d28de9f11cf))
* increase column width in table display for better formatting ([3fc28a5](https://github.com/mohamed-rekiba/cloudkit-cli/commit/3fc28a544ff07b93487e684616e5bb8aa5d37199))
* merge AWS session info into existing prompt instead of replacing it ([8504dca](https://github.com/mohamed-rekiba/cloudkit-cli/commit/8504dcaf96477b21461ca632b7ab530b599d601a))
* preserve original PROMPT to prevent stacking on repeated calls ([25f65d0](https://github.com/mohamed-rekiba/cloudkit-cli/commit/25f65d04be2ad60ec0876973bb168b90a75707fd))
* **session:** resolve shellcheck warnings in gcloud session functions ([aa5812c](https://github.com/mohamed-rekiba/cloudkit-cli/commit/aa5812c2ec95e4c2209c052365c3ec64ed9fc9de))
* update usage message for port-forward command in ec2 script ([afa9c67](https://github.com/mohamed-rekiba/cloudkit-cli/commit/afa9c67962bfb231b92e6a965bb75ea96ae4d6ec))
