# Data Master yo‘l xaritasi

## Qabul qilingan qarorlar

- `T/r` ustuni saqlanadigan qiymat emas, joriy ko‘rinish va eksport tartibi bo‘yicha qayta hisoblanadi.
- Import qilingan `T/r` qiymatlari tashlab yuboriladi.
- Standart eksport katalogi: `Downloads/Futsuga Office/Exports`.
- Undo/redo tarixi faqat joriy dastur seansida saqlanadi.
- SQL natijasi avval vaqtinchalik ko‘rinish bo‘ladi; foydalanuvchi xohlasa yangi baza sifatida saqlaydi.

## Bajarilgan

- Keng eksport oynasi va ixtiyoriy natija katalogi.
- Excel eksportida Times New Roman 14, markazlash va uzun matnni o‘rash.
- `T/r` avtomatik raqamlash va filtrlangan eksportda qayta raqamlash.
- Sarlavha va ma’lumotga mos avtomatik ustun kengligi.
- Data Master ochilganda yopiladigan, foydalanuvchi qayta ochadigan yon menyu.
- Asosiy amallarga Fyne piktogrammalari.
- Bazani ochmasdan qayta nomlash, nusxalash va o‘chirish.
- Katakni ikki marta bosib o‘sha joyning o‘zida tahrirlash; Enter bilan tasdiqlash va Escape bilan bekor qilish.
- Bir nechta qatorni belgilash va birgalikda o‘chirish.
- Ko‘p katak tanlash rejimi va tanlangan kataklarni birgalikda tozalash.
- Joriy seans uchun 100 qadamli undo/redo hamda Ctrl+Z/Ctrl+Y.
- Xavfsiz `:s=` buyruqlari: `SELECT` va `WITH ... SELECT`, 3 soniya va 10 000 qator cheklovi.
- SQL natijasini jadvalda ko‘rish, nusxalash va yangi Data Master bazasi sifatida saqlash.
- Alohida SQLite ish maydoni: `.db/.sqlite/.sqlite3` tanlash, jadval/view ro‘yxati, xavfsiz SELECT, natijani nusxalash yoki Data Master bazasiga saqlash.
- Excel-uslubidagi drag diapazon tanlovi, Ctrl bilan qo‘shish, Shift bilan kengaytirish, qator va ustunni to‘liq tanlash.
- O‘ng tugma kontekst menyusi, Ctrl+C/Ctrl+X/Ctrl+V, Delete va Ctrl+A.
- Tab, Enter, yo‘nalish tugmalari, Shift+yo‘nalish, Home/End va Ctrl+yo‘nalish navigatsiyasi.
- Katak burchagidan tortib formula yoki qiymatni avtomatik to‘ldirish; `$A1`, `A$1`, `$A$1` murojaatlari.
- Katak ichidagi `:f=` formulalari va faqat bitta qiymat qaytaradigan scalar `:s=` SQL.
- Ctrl+F/Ctrl+H qidirish va almashtirish, ko‘p ustunli saralash va noyob qiymatlar filtri.
- Katta paste uchun tasdiq oynasi, Ctrl+Enter bilan diapazonni to‘ldirish va qator/ustunlarni muzlatish.

## Keyingi bosqich

1. Icon-only tugmalar uchun hover tooltiplar.
2. SQLite ish maydoniga schema tafsilotlari, query tarixi va bir nechta ochiq fayl/tab qo‘shish.
3. Matnni ajratish/birlashtirish va qo‘shimcha ma’lumot tozalash amallari.
4. Bazalararo lookup/join hamda guruhlash: count, sum, average.
5. Importdan oldin ustunlarni moslashtirish va ma’lumot preview oynasi.
6. Foydalanuvchi keyinroq so‘raganda ustun/katak ma’lumot turlari.
