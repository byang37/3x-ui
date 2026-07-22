[English](./README.md) | [中文](./README.zh_CN.md) | [العربية](./README.ar_EG.md) | [Español](./README.es_ES.md) | [فارسی](./README.fa_IR.md) | [Русский](./README.ru_RU.md) | [Türkçe](./README.tr_TR.md)

# 3X-UI Fork: Multiplicador de Tráfico

Este fork personal sigue el proyecto 3X-UI upstream y documenta las funciones implementadas fuera de él.

## Función añadida: Multiplicador de Tráfico Inbound

- Añade un campo de multiplicador de tráfico a los formularios de crear y editar inbound.
- El valor predeterminado es 1 y conserva el comportamiento upstream.
- Con el valor 2, el tráfico de subida y descarga del inbound se contabiliza al doble del uso real.
- El tráfico por cliente, la cuota restante y la comprobación de límite usan contadores ponderados.
- El multiplicador se sincroniza con la configuración inbound de nodos remotos.
- Los enlaces de suscripción no cambian; el uso y la cuota mostrados usan contadores de cliente ponderados.

## Instalar Este Fork

~~~bash
bash <(curl -Ls https://raw.githubusercontent.com/byang37/3x-ui/main/install.sh)
~~~

## Referencia Upstream

Basado en [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui).
