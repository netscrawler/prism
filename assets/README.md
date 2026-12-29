# Встроенные ресурсы

- `js/echarts.min.js` — полная сборка Apache ECharts 5.6.0 из `dist/echarts.min.js` пакета [`echarts@5.6.0`](https://www.npmjs.com/package/echarts/v/5.6.0). Лицензия Apache 2.0 и уведомление из дистрибутива лежат рядом в `js/echarts.LICENSE` и `js/echarts.NOTICE`.
- `js/init.js` — инициализация SVG-графиков отчёта. Проверка скрипта выполняется командой `node --test assets/js/init.test.cjs`.
- `world.json` — контуры [Natural Earth Admin 0 Countries 1:110m](https://github.com/nvkelso/natural-earth-vector/blob/master/geojson/ne_110m_admin_0_countries.geojson) (public domain). Ключи — ISO_A2_EH, для двух контуров без кода — ADM0_A3 (только фон). Каждое кольцо записано как замкнутый путь SVG в координатах (180 + долгота, 90 − широта) с точностью 0,1°. В этом масштабе отсутствуют некоторые небольшие территории.
