package db

import (
	"database/sql"
	"encoding/json"
)

func seed(db *sql.DB) error {
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM delivery_zones`).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if err := seedZones(db); err != nil {
			return err
		}
	}

	if err := db.QueryRow(`SELECT COUNT(*) FROM products`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	return seedProducts(db)
}

func seedZones(db *sql.DB) error {
	zones := []struct {
		id, viloyat, latn, cyrl, ru string
		fee                         int64
		eta                         string
	}{
		{"andijon-center", "andijon", "Andijon shahri", "Андижон шаҳри", "Город Андижан", 25000, "2–4"},
		{"andijon-region", "andijon", "Andijon tumanlari", "Андижон туманлари", "Районы Андижана", 35000, "3–5"},
		{"buxoro-center", "buxoro", "Buxoro shahri", "Бухоро шаҳри", "Город Бухара", 28000, "2–4"},
		{"buxoro-region", "buxoro", "Buxoro tumanlari", "Бухоро туманлари", "Районы Бухары", 40000, "3–6"},
		{"fargona-center", "fargona", "Fargʻona / Margʻilon / Qoʻqon", "Фарғона / Марғилон / Қўқон", "Фергана / Маргилан / Коканд", 25000, "2–4"},
		{"fargona-region", "fargona", "Fargʻona tumanlari", "Фарғона туманлари", "Районы Ферганы", 38000, "3–5"},
		{"jizzax-all", "jizzax", "Jizzax viloyati", "Жиззах вилояти", "Джизакская область", 30000, "2–5"},
		{"xorazm-all", "xorazm", "Urganch / Xiva / Xorazm", "Урганч / Хива / Хоразм", "Ургенч / Хива / Хорезм", 45000, "3–6"},
		{"namangan-all", "namangan", "Namangan viloyati", "Наманган вилояти", "Наманганская область", 28000, "2–5"},
		{"navoiy-all", "navoiy", "Navoiy viloyati", "Навоий вилояти", "Навоийская область", 35000, "3–5"},
		{"qashqa-all", "qashqadaryo", "Qarshi / Shahrisabz", "Қарши / Шаҳрисабз", "Карши / Шахрисабз", 35000, "3–5"},
		{"samarqand-center", "samarqand", "Samarqand shahri", "Самарқанд шаҳри", "Город Самарканд", 22000, "1–3"},
		{"samarqand-region", "samarqand", "Samarqand tumanlari", "Самарқанд туманлари", "Районы Самарканда", 32000, "2–4"},
		{"sirdaryo-all", "sirdaryo", "Sirdaryo viloyati", "Сирдарё вилояти", "Сырдарьинская область", 28000, "2–4"},
		{"surxon-all", "surxondaryo", "Termiz / Surxondaryo", "Термиз / Сурхондарё", "Термез / Сурхандарья", 45000, "3–6"},
		{"toshkent-city", "toshkent", "Toshkent shahri", "Тошкент шаҳри", "Город Ташкент", 15000, "1–2"},
		{"toshkent-region", "toshkent", "Toshkent viloyati tumanlari", "Тошкент вилояти туманлари", "Районы Ташкентской области", 25000, "1–3"},
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT INTO delivery_zones
		(id, viloyat_id, name_uz_latn, name_uz_cyrl, name_ru, fee_uzs, eta_days)
		VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, z := range zones {
		if _, err := stmt.Exec(z.id, z.viloyat, z.latn, z.cyrl, z.ru, z.fee, z.eta); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type seedProduct struct {
	id, audience, category, image string
	price                         int64
	discount                      int
	nameL, nameC, nameR           string
	descL, descC, descR           string
	sizes, colors                 []string
}

func seedProducts(db *sql.DB) error {
	products := []seedProduct{
		{"m-cloth-01", "men", "cloth", "https://images.unsplash.com/photo-1602810318383-e386cc2a3ccf?auto=format&fit=crop&w=900&q=80", 850000, 10,
			"Klassik koʻylak", "Классик кўйлак", "Классическая рубашка",
			"Ish, oila va bayram uchun toza paxta koʻylak.", "Иш, оила ва байрам учун тоза пахта кўйлак.", "Хлопковая рубашка для работы, семьи и праздников.",
			[]string{"S", "M", "L", "XL"}, []string{"Oq", "Moviy"}},
		{"m-cloth-03", "men", "cloth", "https://images.unsplash.com/photo-1593030761757-71fae45fa0e7?auto=format&fit=crop&w=900&q=80", 2650000, 15,
			"Jun kostyum pidjagi", "Жун костюм пиджаги", "Шерстяной пиджак",
			"Toʻy va uchrashuvlar uchun strukturaviy pidjak.", "Тўй ва учрашувлар учун структуравий пиджак.", "Структурный пиджак для торжеств.",
			[]string{"S", "M", "L", "XL"}, []string{"Toʻq koʻk", "Kulrang"}},
		{"w-cloth-01", "women", "cloth", "https://images.unsplash.com/photo-1561442748-c50715dc32f6?auto=format&fit=crop&w=900&q=80", 1600000, 12,
			"Uzun kamtarona koʻylak", "Узун камтарона кўйлак", "Длинное скромное платье",
			"Toʻliq yopiq uzun koʻylak — mehmon va bayram uchun.", "Тўлиқ ёпиқ узун кўйлак — меҳмон ва байрам учун.", "Длинное закрытое платье.",
			[]string{"XS", "S", "M", "L"}, []string{"Bej", "Qora"}},
		{"w-cloth-04", "women", "cloth", "https://images.unsplash.com/photo-1585728748176-455ac5eed962?auto=format&fit=crop&w=900&q=80", 780000, 8,
			"Hijob bluzkasi", "Ҳижоб блузкаси", "Блуза под хиджаб",
			"Uzun yengli yopiq bluzka — kundalik uchun.", "Узун енгли ёпиқ блузка — кундалик учун.", "Закрытая блуза с длинным рукавом.",
			[]string{"XS", "S", "M", "L"}, []string{"Oq", "Krem"}},
		{"w-acc-02", "women", "accessories", "https://images.unsplash.com/photo-1601925260368-ae2f83cf8b7f?auto=format&fit=crop&w=900&q=80", 480000, 20,
			"Ipak roʻmol", "Ипак рўмол", "Шёлковый платок",
			"Issiq naqshli ipak roʻmol — hijob yoki boʻyin uchun.", "Иссиқ нақшли ипак рўмол.", "Шёлковый платок с тёплым узором.",
			[]string{"One Size"}, []string{"Oltin"}},
		{"k-cloth-02", "kids", "cloth", "https://images.unsplash.com/photo-1476703993599-0035a21b17a9?auto=format&fit=crop&w=900&q=80", 560000, 10,
			"Oilaviy kiyim", "Оилавий кийим", "Семейный наряд",
			"Bayram va mehmonga borish uchun qulay kiyim.", "Байрам ва меҳмонга бориш учун қулай кийим.", "Удобный наряд для праздников.",
			[]string{"2Y", "4Y", "6Y", "8Y"}, []string{"Krem", "Toʻq koʻk"}},
		{"m-shoes-01", "men", "shoes", "https://images.unsplash.com/photo-1533867617858-e7b97e060852?auto=format&fit=crop&w=900&q=80", 1800000, 0,
			"Charm oxford", "Чарм oxford", "Кожаные оксфорды",
			"Rasmiy charm tufli — marosim va ofis uchun.", "Расмий чарм туфли.", "Классические кожаные туфли.",
			[]string{"40", "41", "42", "43", "44"}, []string{"Qora", "Jigarrang"}},
		{"k-shoes-01", "kids", "shoes", "https://images.unsplash.com/photo-1514989940723-e8e51635b782?auto=format&fit=crop&w=900&q=80", 520000, 0,
			"Maktab tuflisi", "Мактаб туфлиси", "Школьная обувь",
			"Velcro qulay maktab tuflisi.", "Velcro қулай мактаб туфлиси.", "Удобная школьная обувь.",
			[]string{"24", "26", "28", "30", "32"}, []string{"Koʻk", "Qora"}},
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT INTO products (
		id, name_uz_latn, name_uz_cyrl, name_ru,
		desc_uz_latn, desc_uz_cyrl, desc_ru,
		price, discount_percent, audience, category, image,
		images_json, sizes_json, colors_json, in_stock
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, p := range products {
		sizes, _ := json.Marshal(p.sizes)
		colors, _ := json.Marshal(p.colors)
		images, _ := json.Marshal([]string{p.image})
		if _, err := stmt.Exec(
			p.id, p.nameL, p.nameC, p.nameR,
			p.descL, p.descC, p.descR,
			p.price, p.discount, p.audience, p.category, p.image,
			string(images), string(sizes), string(colors),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}
