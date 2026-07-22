[English](./README.md) | [中文](./README.zh_CN.md) | [العربية](./README.ar_EG.md) | [Español](./README.es_ES.md) | [فارسی](./README.fa_IR.md) | [Русский](./README.ru_RU.md) | [Türkçe](./README.tr_TR.md)

# فورک 3X-UI: ضریب ترافیک

این یک فورک شخصی است که با پروژه اصلی 3X-UI همگام می‌ماند و قابلیت‌های افزوده‌شده خارج از upstream را مستند می‌کند.

## قابلیت افزوده‌شده: ضریب ترافیک Inbound

- فیلد ضریب ترافیک به فرم‌های افزودن و ویرایش inbound افزوده شده است.
- مقدار پیش‌فرض 1 رفتار upstream را حفظ می‌کند.
- با مقدار 2، ترافیک آپلود و دانلود inbound دو برابر مصرف واقعی محاسبه می‌شود.
- ترافیک هر client، سهمیه باقی‌مانده و بررسی عبور از سقف بر اساس شمارنده‌های وزن‌دهی‌شده هستند.
- ضریب با پیکربندی inbound گره‌های راه دور همگام می‌شود.
- لینک‌های subscription تغییر نمی‌کنند و مقادیر نمایش‌داده‌شده از شمارنده‌های وزن‌دهی‌شده استفاده می‌کنند.

## نصب این فورک

~~~bash
bash <(curl -Ls https://raw.githubusercontent.com/byang37/3x-ui/main/install.sh)
~~~

## مرجع Upstream

بر پایه [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui) است.
