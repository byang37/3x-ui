[English](./README.md) | [中文](./README.zh_CN.md) | [العربية](./README.ar_EG.md) | [Español](./README.es_ES.md) | [فارسی](./README.fa_IR.md) | [Русский](./README.ru_RU.md) | [Türkçe](./README.tr_TR.md)

# 3X-UI Fork: Множитель Трафика

Это личный fork, который следует за проектом 3X-UI upstream и описывает функции, добавленные вне upstream.

## Добавленная Функция: Множитель Трафика Inbound

- В формы создания и изменения inbound добавлено поле множителя трафика.
- Значение по умолчанию 1 сохраняет поведение upstream.
- При значении 2 upload и download inbound учитываются в двойном размере.
- Трафик клиента, оставшаяся квота и проверка превышения лимита используют взвешенные счетчики.
- Множитель синхронизируется с inbound-конфигурацией удаленных узлов.
- Ссылки подписки не меняются; показанные расход и остаток используют взвешенные счетчики клиентов.

## Установка Этого Fork

~~~bash
bash <(curl -Ls https://raw.githubusercontent.com/byang37/3x-ui/main/install.sh)
~~~

## Ссылка На Upstream

Основан на [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui).
