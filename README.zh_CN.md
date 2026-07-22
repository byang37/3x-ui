[English](./README.md) | [中文](./README.zh_CN.md) | [العربية](./README.ar_EG.md) | [Español](./README.es_ES.md) | [فارسی](./README.fa_IR.md) | [Русский](./README.ru_RU.md) | [Türkçe](./README.tr_TR.md)

# 3X-UI Fork：流量倍率

这是一个跟随 3X-UI 主仓库更新的个人 fork，README 仅说明主仓库之外实现的功能。

## 新增功能：入站流量倍率

- 在“添加入站”和“修改入站”中增加“流量倍率”输入框。
- 默认值为 1，保持主仓库原有行为。
- 设置为 2 时，入站上传和下载按实际使用量的 2 倍统计。
- 单个客户端流量、剩余流量和流量超限判断都使用加权后的流量计数。
- 多节点/远程节点同步入站配置时会携带该倍率。
- 订阅链接本身不变；订阅显示的使用量和剩余流量基于加权后的客户端计数。

## 安装本 Fork

~~~bash
bash <(curl -Ls https://raw.githubusercontent.com/byang37/3x-ui/main/install.sh)
~~~

## 主仓库引用

本 fork 基于 [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui)。
