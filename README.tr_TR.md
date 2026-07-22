[English](./README.md) | [中文](./README.zh_CN.md) | [العربية](./README.ar_EG.md) | [Español](./README.es_ES.md) | [فارسی](./README.fa_IR.md) | [Русский](./README.ru_RU.md) | [Türkçe](./README.tr_TR.md)

# 3X-UI Fork: Trafik Çarpanı

Bu kişisel fork, 3X-UI upstream projesini takip eder ve upstream dışında eklenen özellikleri açıklar.

## Eklenen Özellik: Inbound Trafik Çarpanı

- Inbound ekleme ve düzenleme formlarına trafik çarpanı alanı eklenir.
- Varsayılan değer 1 olup upstream davranışını korur.
- Değer 2 olduğunda inbound upload ve download trafiği gerçek kullanımın iki katı sayılır.
- İstemci trafiği, kalan kota ve kota aşımı denetimi ağırlıklı sayaçları kullanır.
- Çarpan, uzak düğümlerin inbound yapılandırmasıyla eşitlenir.
- Abonelik bağlantıları değişmez; gösterilen kullanım ve kalan kota ağırlıklı istemci sayaçlarını kullanır.

## Bu Fork'u Kurma

~~~bash
bash <(curl -Ls https://raw.githubusercontent.com/byang37/3x-ui/main/install.sh)
~~~

## Upstream Referansı

[MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui) temel alınmıştır.
