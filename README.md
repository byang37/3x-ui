[English](./README.md) | [中文](./README.zh_CN.md) | [العربية](./README.ar_EG.md) | [Español](./README.es_ES.md) | [فارسی](./README.fa_IR.md) | [Русский](./README.ru_RU.md) | [Türkçe](./README.tr_TR.md)

# 3X-UI Fork: Traffic Multiplier

This personal fork follows 3X-UI upstream while documenting features implemented outside the upstream project.

## Added Feature: Inbound Traffic Multiplier

- Adds a Traffic Multiplier field to Add Inbound and Edit Inbound.
- The default is 1, preserving upstream behavior.
- A multiplier of 2 counts inbound upload and download as twice the actual usage.
- Per-client traffic, remaining quota, and quota-exceeded checks use weighted traffic counters.
- The multiplier is synchronized with remote-node inbound configuration.
- Subscription links are unchanged; displayed usage and remaining quota use weighted client counters.

## Install This Fork

~~~bash
bash <(curl -Ls https://raw.githubusercontent.com/byang37/3x-ui/main/install.sh)
~~~

## Upstream Reference

Based on [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui).
