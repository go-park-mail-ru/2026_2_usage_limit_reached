-- Тестовые данные для разработки (dev seed).
-- Все пользователи: пароль Password123!  (bcrypt cost 10; замените хеши, если приложение использует другой алгоритм)
-- Идентификаторы детерминированы (uuid v5), поэтому ссылки между таблицами стабильны.
-- Ключи аватарок вида avatars/seed/<username>.png — файлы лежат в seed/avatars и загружаются в S3 отдельно (см. README).

-- Пользователи
INSERT INTO "user" (id, username, nickname, email, password_hash, avatar_key, status, created_at) VALUES
  ('0b3adb2f-ede5-544d-83c1-9810168d00f1', 'anna_kornilova', 'Анна Корнилова', 'anna.kornilova@example.com', '$2b$10$qC22arvFKrTh2w1fW.tZguRYGJRCaOILSgdmJfGaslw8qEkQfFhPO', 'avatars/seed/anna_kornilova.png', 'active', '2026-09-01 12:00:00+03'),
  ('6b030622-ac23-5cab-8db2-707c04a38fe8', 'maxim_orlov', 'Максим Орлов', 'maxim.orlov@example.com', '$2b$10$qC22arvFKrTh2w1fW.tZguRYGJRCaOILSgdmJfGaslw8qEkQfFhPO', 'avatars/seed/maxim_orlov.png', 'active', '2026-09-02 12:00:00+03'),
  ('2b24348d-73d4-503d-8b54-5820b4da94b2', 'elena_sokolova', 'Елена Соколова', 'elena.sokolova@example.com', '$2b$10$qC22arvFKrTh2w1fW.tZguRYGJRCaOILSgdmJfGaslw8qEkQfFhPO', 'avatars/seed/elena_sokolova.png', 'active', '2026-09-03 12:00:00+03'),
  ('23497e59-94d8-59b5-ba9b-f4a0ddd3c880', 'dmitry_volkov', 'Дмитрий Волков', 'dmitry.volkov@example.com', '$2b$10$qC22arvFKrTh2w1fW.tZguRYGJRCaOILSgdmJfGaslw8qEkQfFhPO', 'avatars/seed/dmitry_volkov.png', 'active', '2026-09-04 12:00:00+03'),
  ('6bbf55c1-0e52-5387-91c1-a10750956d18', 'ivan_petrov', 'Иван Петров', 'ivan.petrov@example.com', '$2b$10$qC22arvFKrTh2w1fW.tZguRYGJRCaOILSgdmJfGaslw8qEkQfFhPO', 'avatars/seed/ivan_petrov.png', 'active', '2026-09-05 12:00:00+03'),
  ('1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', 'olga_smirnova', 'Ольга Смирнова', 'olga.smirnova@example.com', '$2b$10$qC22arvFKrTh2w1fW.tZguRYGJRCaOILSgdmJfGaslw8qEkQfFhPO', 'avatars/seed/olga_smirnova.png', 'active', '2026-09-06 12:00:00+03'),
  ('926b4e9a-1064-559e-bd35-644550b97d68', 'sergey_nikitin', 'Сергей Никитин', 'sergey.nikitin@example.com', '$2b$10$qC22arvFKrTh2w1fW.tZguRYGJRCaOILSgdmJfGaslw8qEkQfFhPO', 'avatars/seed/sergey_nikitin.png', 'active', '2026-09-07 12:00:00+03'),
  ('7e470975-fe84-5670-9a25-19c4411ca8f6', 'maria_belova', 'Мария Белова', 'maria.belova@example.com', '$2b$10$qC22arvFKrTh2w1fW.tZguRYGJRCaOILSgdmJfGaslw8qEkQfFhPO', NULL, 'active', '2026-09-08 12:00:00+03');

-- Авторы
INSERT INTO author (id, bio, category, created_at) VALUES
  ('0b3adb2f-ede5-544d-83c1-9810168d00f1', 'Иллюстратор и скетчер. Рисую городские зарисовки, делюсь процессом, ошибками и разборами работ.', 'Искусство', '2026-09-01 12:30:00+03'),
  ('6b030622-ac23-5cab-8db2-707c04a38fe8', 'Backend-разработчик на Go. Пишу про базы данных, транзакции и архитектуру сервисов без воды.', 'Программирование', '2026-09-02 12:30:00+03'),
  ('2b24348d-73d4-503d-8b54-5820b4da94b2', 'Путешествую по северу России с рюкзаком и камерой. Маршруты, бюджеты и честные впечатления.', 'Путешествия', '2026-09-03 12:30:00+03'),
  ('23497e59-94d8-59b5-ba9b-f4a0ddd3c880', 'Гитарист и автор песен. Объясняю теорию простыми словами и показываю, как записывать музыку дома.', 'Музыка', '2026-09-04 12:30:00+03');

-- Платные уровни подписки (нужны для закрытых постов и подписок)
INSERT INTO subscription_type (id, author_id, name, description, created_at) VALUES
  ('6a394c25-9dfe-51f6-abab-a59eae31b724', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'Друг студии', 'Доступ к разборам палитры и видеоурокам по скетчингу.', '2026-09-20 10:00:00+03'),
  ('8e21101c-6c49-5fd9-b9ea-70f1df168b1d', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'Сторонник', 'Закрытые разборы кода и материалы с практикой на Go и PostgreSQL.', '2026-09-20 10:00:00+03');

-- Тарифные планы
INSERT INTO billing_plan (id, subscription_type_id, interval_unit, interval_count, amount_minor, currency, created_at) VALUES
  ('a1b2c3d4-1111-5222-8333-444455556661', '6a394c25-9dfe-51f6-abab-a59eae31b724', 'month', 1, 30000, 'RUB', '2026-09-20 10:05:00+03'),
  ('a1b2c3d4-1111-5222-8333-444455556662', '8e21101c-6c49-5fd9-b9ea-70f1df168b1d', 'month', 1, 50000, 'RUB', '2026-09-20 10:05:00+03');

-- Посты (опубликованные и черновики)
INSERT INTO post (id, author_id, title, body, status, published_at, created_at, updated_at) VALUES
  ('a8ed24b9-2a50-529e-8db1-aeb94a2a2a06', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'Как я начала вести скетчбук: первые 30 дней', 'Месяц назад я решила рисовать каждый день хотя бы по десять минут. Правило одно: никаких «плохих» страниц, любая страница считается.

Первая неделя была самой сложной: рука не слушалась, а внутренний критик говорил громче карандаша. Помогло ограничение по времени. Таймер на десять минут снимает вопрос «с чего начать».

К концу месяца я заметила, что стала быстрее находить главное в сюжете. Покажу лучшие и худшие развороты в следующем посте.', 'published', '2026-10-02 10:15:00+03', '2026-10-02 09:15:00+03', '2026-10-02 10:15:00+03'),
  ('2013e526-f1a0-5e46-93d3-5158aeb697d9', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'Осенний Петербург: набросок углём за 20 минут', 'Сегодня рисовала набережную Фонтанки прямо с натуры. Уголь хорош тем, что не даёт увлечься мелочами: либо ловишь свет и тень, либо ничего.

Порядок работы: лёгкая композиционная сетка, затем самые тёмные пятна, и только потом линии. Серые тона растушёвывала пальцем и ластиком.

Если хотите, сделаю видеоразбор этого наброска.', 'published', '2026-10-14 18:40:00+03', '2026-10-14 17:40:00+03', '2026-10-14 18:40:00+03'),
  ('386117b2-a107-57c8-bdd6-caa5f9866775', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'Разбор палитры: как подобрать цвета для вечернего города', 'Закрытый разбор для поддержавших студию. Разбираем, как собрать вечернюю палитру из пяти цветов: тёплый свет окон, холодное небо, нейтральные тени.

В посте: схема подбора, готовые наборы HEX и мои типичные ошибки с насыщенностью.', 'published', '2026-10-27 12:05:00+03', '2026-10-27 11:05:00+03', '2026-10-27 12:05:00+03'),
  ('c056a1a5-8473-54a3-9a05-45a92a895d4d', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'Идея для серии: окна старых домов', 'Набросок плана: пять зарисовок окон в разное время суток. Нужно найти фактурные фасады и выбрать единую технику (уголь или сухая пастель).', 'draft', NULL, '2026-11-03 19:10:00+03', '2026-11-03 21:10:00+03'),
  ('6e83c341-841b-5a25-bc7f-ebf3c6b480e1', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'Context в Go: что передавать, а что нет', 'context.Context создан для отмены и дедлайнов, а не для передачи любых зависимостей. Хорошее правило: в контекст кладём только то, что относится к запросу целиком, например идентификатор запроса или данные авторизованного пользователя.

Логгер, пул соединений и конфиг в контекст не кладём: они передаются явно через конструкторы. Тогда зависимости видны в сигнатурах и их легко подменять в тестах.

Отдельное правило: контекст всегда первый аргумент и никогда не хранится в структурах.', 'published', '2026-10-05 09:30:00+03', '2026-10-05 08:30:00+03', '2026-10-05 09:30:00+03'),
  ('2c2f4fba-2628-5e73-8c21-7d0dae3af7a6', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'Keyset-пагинация вместо OFFSET: почему и как', 'OFFSET заставляет базу прочитать и выбросить все пропущенные строки, поэтому на глубоких страницах запросы замедляются. К тому же при вставке новых записей элементы дублируются или пропадают.

Keyset-пагинация запоминает последнюю строку страницы и просит следующие после неё: WHERE (published_at, id) < ($1, $2) ORDER BY published_at DESC, id DESC. Второе поле в сортировке нужно для стабильного порядка при равных датах.

Курсор удобно отдавать клиенту как непрозрачную строку (base64 от JSON).', 'published', '2026-10-19 20:10:00+03', '2026-10-19 19:10:00+03', '2026-10-19 20:10:00+03'),
  ('34a6c8b8-cb6f-54f1-bd19-7aac06c4f7bb', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'Разбор транзакции оплаты: блокировки и идемпотентность', 'Закрытый разбор для сторонников. Показываю, как устроена обработка успешного платежа: блокировка заказа и попытки в одном порядке, повторяемый результат при дубле вебхука и возврат при двойной оплате.

В посте: схема состояний заказа, SQL блокировок и таблица тестовых случаев.', 'published', '2026-11-02 11:00:00+03', '2026-11-02 10:00:00+03', '2026-11-02 11:00:00+03'),
  ('ec4d9102-e568-5383-be24-db399d7d1577', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'Заметки к докладу про pgx', 'План: пул соединений, транзакции через BeginTxFunc, обработка ошибок Postgres по коду, батчи. Добавить пример с идемпотентным INSERT ... ON CONFLICT.', 'draft', NULL, '2026-11-05 20:30:00+03', '2026-11-05 22:30:00+03'),
  ('486b3492-7a30-5fad-abd0-b7a329bcec4c', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'Три дня в Карелии: маршрут и бюджет', 'Поехали вдвоём на выходные плюс пятница: Петрозаводск, Кивач и Рускеала. На машине из Петербурга около шести часов с остановками.

По деньгам вышло примерно 18 тысяч на двоих: жильё, бензин, входные билеты и еда. Самой дорогой оказалась парковая зона в Рускеале, зато там действительно красиво.

Главный совет: бронируйте жильё заранее, в сезон свободных мест почти нет.', 'published', '2026-10-08 08:20:00+03', '2026-10-08 07:20:00+03', '2026-10-08 08:20:00+03'),
  ('cc5d45c9-8dcb-5957-aec8-411e4656d354', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'Что взять в поход на выходные: чек-лист без лишнего', 'После десятка выходных в лесу вес моего рюкзака уменьшился на четыре килограмма. Главное — брать вещи под сценарий, а не «на всякий случай».

Обязательное: нормальная обувь, запасные носки, дождевик, налобный фонарь, аптечка и вода с запасом. Остальное обсуждаемо.

Главная ошибка новичков — много одежды и мало еды.', 'published', '2026-10-22 16:45:00+03', '2026-10-22 15:45:00+03', '2026-10-22 16:45:00+03'),
  ('60e5c7ec-0dec-5c9f-9f6a-62d7d9e1dbee', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'Кольский полуостров осенью: стоит ли ехать', 'Коротко: да, но если вы готовы к погоде. В октябре уже холодно, зато мало людей, а на небе реально можно увидеть сияние.

Мы ездили на четыре дня: Териберка, Хибины и Мурманск. Тёплая одежда и непромокаемая обувь обязательны, а пауэрбанк лучше держать во внутреннем кармане.', 'published', '2026-11-04 13:30:00+03', '2026-11-04 12:30:00+03', '2026-11-04 13:30:00+03'),
  ('30679fbe-da22-5473-b6b6-7691f3cb9d8d', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', 'Три аккорда, которых хватит для первой песни', 'Для начала достаточно трёх аккордов: Am, F и C в ладу ля минор или G, C и D в соль мажоре. На них написаны сотни песен.

Попробуйте сначала играть ровным боем: вниз-вниз-вверх-вверх-вниз-вверх. Не торопитесь: ровный ритм важнее скорости.

В следующих постах разберу, как переходить между аккордами без пауз.', 'published', '2026-10-10 19:00:00+03', '2026-10-10 18:00:00+03', '2026-10-10 19:00:00+03'),
  ('b9832dee-4183-56d5-aafb-3b779ecf6b5c', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', 'Запись гитары дома: микрофон или линия?', 'Если комната не обработана, акустику лучше писать микрофоном, поставленным в 20–30 см от двенадцатого лада и чуть в сторону от резонаторного отверстия. Электрогитару — через линейный вход аудиоинтерфейса с эмуляцией кабинета.

Не гонитесь за дорогим оборудованием: качество исполнения слышно лучше, чем разница в микрофонах.', 'published', '2026-10-24 21:15:00+03', '2026-10-24 20:15:00+03', '2026-10-24 21:15:00+03'),
  ('e0c89885-ffe9-5bd6-9131-d8245d4d74c2', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', 'Текст новой песни (черновик)', 'Куплет 1: «Осень входит в город тихо, без звонка...»
Припев пока не придумал, думаю про тему возвращения домой.', 'draft', NULL, '2026-11-06 21:40:00+03', '2026-11-06 23:40:00+03');

-- Закрытые посты: расписание доступа по подписке
INSERT INTO post_access_stage (post_id, starts_at, subscription_type_id) VALUES
  ('386117b2-a107-57c8-bdd6-caa5f9866775', '2026-10-27 12:05:00+03', '6a394c25-9dfe-51f6-abab-a59eae31b724'),
  ('34a6c8b8-cb6f-54f1-bd19-7aac06c4f7bb', '2026-11-02 11:00:00+03', '8e21101c-6c49-5fd9-b9ea-70f1df168b1d');

-- Лайки
INSERT INTO post_like (id, post_id, user_id, created_at) VALUES
  ('b0a69811-887c-52a2-b974-b30ea80e9349', '6e83c341-841b-5a25-bc7f-ebf3c6b480e1', '6bbf55c1-0e52-5387-91c1-a10750956d18', '2026-10-05 10:07:00+03'),
  ('1fab2826-98eb-5aa8-9b5e-b161ee68d394', '6e83c341-841b-5a25-bc7f-ebf3c6b480e1', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', '2026-10-05 10:44:00+03'),
  ('0ab73471-ff8d-5cb6-93a1-d8681bd6d759', '6e83c341-841b-5a25-bc7f-ebf3c6b480e1', '926b4e9a-1064-559e-bd35-644550b97d68', '2026-10-05 11:21:00+03'),
  ('15bd3d00-666c-55e7-b5f4-2ca7e568d019', '6e83c341-841b-5a25-bc7f-ebf3c6b480e1', '7e470975-fe84-5670-9a25-19c4411ca8f6', '2026-10-05 11:58:00+03'),
  ('6e668719-8da9-5c02-921e-fcbbf4a4dc89', '6e83c341-841b-5a25-bc7f-ebf3c6b480e1', '0b3adb2f-ede5-544d-83c1-9810168d00f1', '2026-10-05 12:35:00+03'),
  ('f92695ca-8c7b-5d4d-b820-f43f22f179e6', '6e83c341-841b-5a25-bc7f-ebf3c6b480e1', '2b24348d-73d4-503d-8b54-5820b4da94b2', '2026-10-05 13:12:00+03'),
  ('9c3320fe-7cfb-5a99-8fe2-cb019206991d', '2c2f4fba-2628-5e73-8c21-7d0dae3af7a6', '6bbf55c1-0e52-5387-91c1-a10750956d18', '2026-10-19 20:47:00+03'),
  ('29340f8c-c262-5d9c-94cb-3e623969a81c', '2c2f4fba-2628-5e73-8c21-7d0dae3af7a6', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', '2026-10-19 21:24:00+03'),
  ('943db29d-b928-5897-bc47-1eebb6aeb9c9', '2c2f4fba-2628-5e73-8c21-7d0dae3af7a6', '926b4e9a-1064-559e-bd35-644550b97d68', '2026-10-19 22:01:00+03'),
  ('5e3c80ad-8a30-56c3-a33f-f87d480a8645', '2c2f4fba-2628-5e73-8c21-7d0dae3af7a6', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', '2026-10-19 22:38:00+03'),
  ('cafbcde7-b37e-5166-a07f-e88e88b92c3c', 'a8ed24b9-2a50-529e-8db1-aeb94a2a2a06', '6bbf55c1-0e52-5387-91c1-a10750956d18', '2026-10-02 10:52:00+03'),
  ('0a06ae48-b27c-5503-add2-7b45efe9f0d2', 'a8ed24b9-2a50-529e-8db1-aeb94a2a2a06', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', '2026-10-02 11:29:00+03'),
  ('2bce292e-33c2-5ea0-90e6-5cd62fd10708', 'a8ed24b9-2a50-529e-8db1-aeb94a2a2a06', '7e470975-fe84-5670-9a25-19c4411ca8f6', '2026-10-02 12:06:00+03'),
  ('615e0b95-27b8-53c8-a44e-190934435eb7', 'a8ed24b9-2a50-529e-8db1-aeb94a2a2a06', '2b24348d-73d4-503d-8b54-5820b4da94b2', '2026-10-02 12:43:00+03'),
  ('9fe6e63e-6c9c-5a1c-a5e3-c1d33e8a0376', 'a8ed24b9-2a50-529e-8db1-aeb94a2a2a06', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', '2026-10-02 13:20:00+03'),
  ('4eb25f4e-44df-5d61-9e2b-d9d634d1d58e', 'a8ed24b9-2a50-529e-8db1-aeb94a2a2a06', '6b030622-ac23-5cab-8db2-707c04a38fe8', '2026-10-02 13:57:00+03'),
  ('50e19673-9c73-593d-b928-f897274911df', '2013e526-f1a0-5e46-93d3-5158aeb697d9', '7e470975-fe84-5670-9a25-19c4411ca8f6', '2026-10-14 19:17:00+03'),
  ('253488d0-403e-57fc-8ae7-5fbb4e8e375c', '2013e526-f1a0-5e46-93d3-5158aeb697d9', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', '2026-10-14 19:54:00+03'),
  ('0c745f27-7e82-5c11-baa6-0c3ac9f651ca', '486b3492-7a30-5fad-abd0-b7a329bcec4c', '6bbf55c1-0e52-5387-91c1-a10750956d18', '2026-10-08 08:57:00+03'),
  ('94a9c1ae-fa40-5e83-a3d9-d5e79bf54754', '486b3492-7a30-5fad-abd0-b7a329bcec4c', '0b3adb2f-ede5-544d-83c1-9810168d00f1', '2026-10-08 09:34:00+03'),
  ('349d5137-679a-52f1-9bb7-f7585dcf19a4', '486b3492-7a30-5fad-abd0-b7a329bcec4c', '926b4e9a-1064-559e-bd35-644550b97d68', '2026-10-08 10:11:00+03'),
  ('2742db4f-029a-50be-9c4b-c122529f4a55', '486b3492-7a30-5fad-abd0-b7a329bcec4c', '7e470975-fe84-5670-9a25-19c4411ca8f6', '2026-10-08 10:48:00+03'),
  ('def9b8a3-9b6b-5e56-af91-eb5f40274b8d', '486b3492-7a30-5fad-abd0-b7a329bcec4c', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', '2026-10-08 11:25:00+03'),
  ('7bca9cb9-fa95-5ee2-b57c-d0834ce2a886', 'cc5d45c9-8dcb-5957-aec8-411e4656d354', '6bbf55c1-0e52-5387-91c1-a10750956d18', '2026-10-22 17:22:00+03'),
  ('c85c71c6-5a9a-5089-88e0-b96c27a8b2d1', 'cc5d45c9-8dcb-5957-aec8-411e4656d354', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', '2026-10-22 17:59:00+03'),
  ('7dcf6fae-f55a-58de-9b44-86face53be28', '60e5c7ec-0dec-5c9f-9f6a-62d7d9e1dbee', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', '2026-11-04 14:07:00+03'),
  ('a22b35fc-bbf2-58d7-8bac-afbfdc2aa8f2', '30679fbe-da22-5473-b6b6-7691f3cb9d8d', '6bbf55c1-0e52-5387-91c1-a10750956d18', '2026-10-10 19:37:00+03'),
  ('36d5ebd8-73ef-5ed1-a76a-a6d321a6aa42', '30679fbe-da22-5473-b6b6-7691f3cb9d8d', '926b4e9a-1064-559e-bd35-644550b97d68', '2026-10-10 20:14:00+03'),
  ('e9945ac3-643a-51d0-9f47-410ff873df78', '30679fbe-da22-5473-b6b6-7691f3cb9d8d', '7e470975-fe84-5670-9a25-19c4411ca8f6', '2026-10-10 20:51:00+03'),
  ('9a139083-27e4-5b27-9c73-f25b2d42b1c8', '30679fbe-da22-5473-b6b6-7691f3cb9d8d', '0b3adb2f-ede5-544d-83c1-9810168d00f1', '2026-10-10 21:28:00+03'),
  ('2f50d5fb-0f40-52bb-82cb-2553c1a2c656', 'b9832dee-4183-56d5-aafb-3b779ecf6b5c', '926b4e9a-1064-559e-bd35-644550b97d68', '2026-10-24 21:52:00+03');

-- Счётчик лайков пересчитываем явно: результат одинаков, есть ли триггер на post_like или нет
UPDATE post p SET likes_count = (SELECT count(*) FROM post_like pl WHERE pl.post_id = p.id)
WHERE p.id IN ('6e83c341-841b-5a25-bc7f-ebf3c6b480e1', '2c2f4fba-2628-5e73-8c21-7d0dae3af7a6', 'a8ed24b9-2a50-529e-8db1-aeb94a2a2a06', '2013e526-f1a0-5e46-93d3-5158aeb697d9', '486b3492-7a30-5fad-abd0-b7a329bcec4c', 'cc5d45c9-8dcb-5957-aec8-411e4656d354', '60e5c7ec-0dec-5c9f-9f6a-62d7d9e1dbee', '30679fbe-da22-5473-b6b6-7691f3cb9d8d', 'b9832dee-4183-56d5-aafb-3b779ecf6b5c');

-- Уведомления авторам о лайках
INSERT INTO notification (id, user_id, event_kind, post_like_id, scheduled_at, sent_at, read_at, created_at) VALUES
  ('81d4c5d9-9201-5ddb-890f-33b73ac2e1ab', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'post_liked', 'b0a69811-887c-52a2-b974-b30ea80e9349', '2026-10-05 10:08:00+03', '2026-10-05 10:08:00+03', '2026-10-05 11:08:00+03', '2026-10-05 10:07:00+03'),
  ('a7675bbe-537f-5ceb-ac6a-6cce1596e562', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'post_liked', '1fab2826-98eb-5aa8-9b5e-b161ee68d394', '2026-10-05 10:45:00+03', '2026-10-05 10:45:00+03', '2026-10-05 11:45:00+03', '2026-10-05 10:44:00+03'),
  ('0eea7d00-5dc7-5530-b36f-3a4c981cb88e', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'post_liked', '0ab73471-ff8d-5cb6-93a1-d8681bd6d759', '2026-10-05 11:22:00+03', '2026-10-05 11:22:00+03', '2026-10-05 12:22:00+03', '2026-10-05 11:21:00+03'),
  ('acf31629-8762-5216-b8b6-20d8e10af4d6', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'post_liked', '15bd3d00-666c-55e7-b5f4-2ca7e568d019', '2026-10-05 11:59:00+03', '2026-10-05 11:59:00+03', '2026-10-05 12:59:00+03', '2026-10-05 11:58:00+03'),
  ('475f006e-5c74-5b94-af9c-ac30590e63d4', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'post_liked', '6e668719-8da9-5c02-921e-fcbbf4a4dc89', '2026-10-05 12:36:00+03', '2026-10-05 12:36:00+03', '2026-10-05 13:36:00+03', '2026-10-05 12:35:00+03'),
  ('7358eb16-e7ba-51ef-9ca0-f392b884840a', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'post_liked', 'f92695ca-8c7b-5d4d-b820-f43f22f179e6', '2026-10-05 13:13:00+03', '2026-10-05 13:13:00+03', '2026-10-05 14:13:00+03', '2026-10-05 13:12:00+03'),
  ('f315164f-50ad-527b-bef3-7605be99d5c7', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'post_liked', '9c3320fe-7cfb-5a99-8fe2-cb019206991d', '2026-10-19 20:48:00+03', '2026-10-19 20:48:00+03', '2026-10-19 21:48:00+03', '2026-10-19 20:47:00+03'),
  ('f7a814da-b323-54fe-9f61-1a768730e555', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'post_liked', '29340f8c-c262-5d9c-94cb-3e623969a81c', '2026-10-19 21:25:00+03', '2026-10-19 21:25:00+03', '2026-10-19 22:25:00+03', '2026-10-19 21:24:00+03'),
  ('b0cf77a8-6fd2-56c3-bf56-0d26ba7cac01', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'post_liked', '943db29d-b928-5897-bc47-1eebb6aeb9c9', '2026-10-19 22:02:00+03', '2026-10-19 22:02:00+03', '2026-10-19 23:02:00+03', '2026-10-19 22:01:00+03'),
  ('f5ba1a9b-3b0c-5e09-ae23-c8b64df76f76', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'post_liked', '5e3c80ad-8a30-56c3-a33f-f87d480a8645', '2026-10-19 22:39:00+03', '2026-10-19 22:39:00+03', '2026-10-19 23:39:00+03', '2026-10-19 22:38:00+03'),
  ('da60e019-d780-5e11-8d26-d1538be24116', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'post_liked', 'cafbcde7-b37e-5166-a07f-e88e88b92c3c', '2026-10-02 10:53:00+03', '2026-10-02 10:53:00+03', '2026-10-02 11:53:00+03', '2026-10-02 10:52:00+03'),
  ('d53d16f5-b05b-593d-828e-039c2d465b9a', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'post_liked', '0a06ae48-b27c-5503-add2-7b45efe9f0d2', '2026-10-02 11:30:00+03', '2026-10-02 11:30:00+03', '2026-10-02 12:30:00+03', '2026-10-02 11:29:00+03'),
  ('ea853c29-670f-5f52-8f8d-11dcb9c14c5f', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'post_liked', '2bce292e-33c2-5ea0-90e6-5cd62fd10708', '2026-10-02 12:07:00+03', '2026-10-02 12:07:00+03', '2026-10-02 13:07:00+03', '2026-10-02 12:06:00+03'),
  ('928e8c27-61d5-56fc-83a8-94a2a26d6a61', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'post_liked', '615e0b95-27b8-53c8-a44e-190934435eb7', '2026-10-02 12:44:00+03', '2026-10-02 12:44:00+03', '2026-10-02 13:44:00+03', '2026-10-02 12:43:00+03'),
  ('e6990691-4b15-55a1-96dd-31a1fd0fcb23', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'post_liked', '9fe6e63e-6c9c-5a1c-a5e3-c1d33e8a0376', '2026-10-02 13:21:00+03', '2026-10-02 13:21:00+03', '2026-10-02 14:21:00+03', '2026-10-02 13:20:00+03'),
  ('a69946ae-d57b-5920-ae2c-d6d71f38a25d', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'post_liked', '4eb25f4e-44df-5d61-9e2b-d9d634d1d58e', '2026-10-02 13:58:00+03', '2026-10-02 13:58:00+03', '2026-10-02 14:58:00+03', '2026-10-02 13:57:00+03'),
  ('06d488cd-c98e-51a6-862b-03a2861c08f1', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'post_liked', '50e19673-9c73-593d-b928-f897274911df', '2026-10-14 19:18:00+03', '2026-10-14 19:18:00+03', '2026-10-14 20:18:00+03', '2026-10-14 19:17:00+03'),
  ('23c649a6-daca-582a-9185-b88c6a232070', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'post_liked', '253488d0-403e-57fc-8ae7-5fbb4e8e375c', '2026-10-14 19:55:00+03', '2026-10-14 19:55:00+03', '2026-10-14 20:55:00+03', '2026-10-14 19:54:00+03'),
  ('ed535ad8-ef75-5be0-82e0-2f09fe51d169', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'post_liked', '0c745f27-7e82-5c11-baa6-0c3ac9f651ca', '2026-10-08 08:58:00+03', '2026-10-08 08:58:00+03', '2026-10-08 09:58:00+03', '2026-10-08 08:57:00+03'),
  ('b9c3231c-a78f-56f6-bd03-9fce4a1384a7', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'post_liked', '94a9c1ae-fa40-5e83-a3d9-d5e79bf54754', '2026-10-08 09:35:00+03', '2026-10-08 09:35:00+03', '2026-10-08 10:35:00+03', '2026-10-08 09:34:00+03'),
  ('678fb4b9-feaf-50f5-a0cc-6b9657f6f2ce', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'post_liked', '349d5137-679a-52f1-9bb7-f7585dcf19a4', '2026-10-08 10:12:00+03', '2026-10-08 10:12:00+03', '2026-10-08 11:12:00+03', '2026-10-08 10:11:00+03'),
  ('bd6ac02e-308a-55d6-a819-67cb847037d0', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'post_liked', '2742db4f-029a-50be-9c4b-c122529f4a55', '2026-10-08 10:49:00+03', '2026-10-08 10:49:00+03', '2026-10-08 11:49:00+03', '2026-10-08 10:48:00+03'),
  ('6dfd75c8-14f3-55e9-a603-9d331a2b2ff2', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'post_liked', 'def9b8a3-9b6b-5e56-af91-eb5f40274b8d', '2026-10-08 11:26:00+03', '2026-10-08 11:26:00+03', '2026-10-08 12:26:00+03', '2026-10-08 11:25:00+03'),
  ('661d00dc-8720-5cdb-a75e-b3a94802dc82', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'post_liked', '7bca9cb9-fa95-5ee2-b57c-d0834ce2a886', '2026-10-22 17:23:00+03', '2026-10-22 17:23:00+03', '2026-10-22 18:23:00+03', '2026-10-22 17:22:00+03'),
  ('6f0c8b21-b0db-5e7f-97c1-592d6d1eae19', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'post_liked', 'c85c71c6-5a9a-5089-88e0-b96c27a8b2d1', '2026-10-22 18:00:00+03', '2026-10-22 18:00:00+03', '2026-10-22 19:00:00+03', '2026-10-22 17:59:00+03'),
  ('7c7f63f8-66bd-5a52-8bb6-efdea97322a8', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'post_liked', '7dcf6fae-f55a-58de-9b44-86face53be28', '2026-11-04 14:08:00+03', '2026-11-04 14:08:00+03', NULL, '2026-11-04 14:07:00+03'),
  ('5331c2aa-4688-5519-9ff5-410c5268190d', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', 'post_liked', 'a22b35fc-bbf2-58d7-8bac-afbfdc2aa8f2', '2026-10-10 19:38:00+03', '2026-10-10 19:38:00+03', '2026-10-10 20:38:00+03', '2026-10-10 19:37:00+03'),
  ('9fa036ba-5a6f-5487-a179-72ecba2dad00', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', 'post_liked', '36d5ebd8-73ef-5ed1-a76a-a6d321a6aa42', '2026-10-10 20:15:00+03', '2026-10-10 20:15:00+03', '2026-10-10 21:15:00+03', '2026-10-10 20:14:00+03'),
  ('a8317ff3-3c8d-5cb0-a189-5cb6511d0ba3', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', 'post_liked', 'e9945ac3-643a-51d0-9f47-410ff873df78', '2026-10-10 20:52:00+03', '2026-10-10 20:52:00+03', '2026-10-10 21:52:00+03', '2026-10-10 20:51:00+03'),
  ('e0354525-64ed-5948-a9b7-4f7f24a32dc4', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', 'post_liked', '9a139083-27e4-5b27-9c73-f25b2d42b1c8', '2026-10-10 21:29:00+03', '2026-10-10 21:29:00+03', '2026-10-10 22:29:00+03', '2026-10-10 21:28:00+03'),
  ('21505cce-df82-57c8-8402-2f6bf9d6ec3e', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', 'post_liked', '2f50d5fb-0f40-52bb-82cb-2553c1a2c656', '2026-10-24 21:53:00+03', '2026-10-24 21:53:00+03', '2026-10-24 22:53:00+03', '2026-10-24 21:52:00+03');

-- Донаты. Порядок как в реальном потоке: заказ pending -> донат -> успешная попытка -> заказ paid, donation.paid = true.
-- (составной FK credited_attempt_id требует, чтобы попытка существовала до перевода заказа в paid)
-- донат #1: ivan_petrov -> anna_kornilova, 150 RUB, paid
INSERT INTO payment_order (id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status, created_at)
VALUES ('5011be83-87bd-5a13-8257-459b58966209', '6bbf55c1-0e52-5387-91c1-a10750956d18', '6bbf55c1-0e52-5387-91c1-a10750956d18:seed-donation-1', 'donation', 'manual', 15000, 'RUB', 'pending', '2026-10-15 12:00:00+03');
INSERT INTO donation (payment_order_id, donor_id, author_id, message, is_anonymous, paid, created_at)
VALUES ('5011be83-87bd-5a13-8257-459b58966209', '6bbf55c1-0e52-5387-91c1-a10750956d18', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'Спасибо за скетчбук-челлендж! Вдохновляет рисовать каждый день.', false, false, '2026-10-15 12:00:00+03');
INSERT INTO payment_attempt (id, payment_order_id, provider, external_transaction_id, status, charged_amount_minor, charged_currency, completed_at, created_at)
VALUES ('04d86cc7-29a8-5664-9dbe-82fa66ba847d', '5011be83-87bd-5a13-8257-459b58966209', 'mock', 'mock_tx_seed_1', 'succeeded', 15000, 'RUB', '2026-10-15 12:00:03+03', '2026-10-15 12:00:00+03');
UPDATE payment_order SET status = 'paid', paid_at = '2026-10-15 12:00:03+03', credited_attempt_id = '04d86cc7-29a8-5664-9dbe-82fa66ba847d' WHERE id = '5011be83-87bd-5a13-8257-459b58966209';
UPDATE donation SET paid = true WHERE payment_order_id = '5011be83-87bd-5a13-8257-459b58966209';
INSERT INTO notification (id, user_id, event_kind, donation_id, scheduled_at, sent_at, created_at)
VALUES ('13ced53c-cd72-5827-8e51-0c4231446f7d', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'donation_received', '5011be83-87bd-5a13-8257-459b58966209', '2026-10-15 12:00:03+03', '2026-10-15 12:00:03+03', '2026-10-15 12:00:03+03');

-- донат #2: olga_smirnova -> maxim_orlov, 300 RUB, paid
INSERT INTO payment_order (id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status, created_at)
VALUES ('07d0e50d-8ee7-52ed-993f-abbe04707b3f', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e:seed-donation-2', 'donation', 'manual', 30000, 'RUB', 'pending', '2026-10-20 09:20:00+03');
INSERT INTO donation (payment_order_id, donor_id, author_id, message, is_anonymous, paid, created_at)
VALUES ('07d0e50d-8ee7-52ed-993f-abbe04707b3f', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'Отличный разбор пагинации, пригодилось на работе.', false, false, '2026-10-20 09:20:00+03');
INSERT INTO payment_attempt (id, payment_order_id, provider, external_transaction_id, status, charged_amount_minor, charged_currency, completed_at, created_at)
VALUES ('14d8ad4c-b1ca-5438-851c-44cab7b5a146', '07d0e50d-8ee7-52ed-993f-abbe04707b3f', 'mock', 'mock_tx_seed_2', 'succeeded', 30000, 'RUB', '2026-10-20 09:20:03+03', '2026-10-20 09:20:00+03');
UPDATE payment_order SET status = 'paid', paid_at = '2026-10-20 09:20:03+03', credited_attempt_id = '14d8ad4c-b1ca-5438-851c-44cab7b5a146' WHERE id = '07d0e50d-8ee7-52ed-993f-abbe04707b3f';
UPDATE donation SET paid = true WHERE payment_order_id = '07d0e50d-8ee7-52ed-993f-abbe04707b3f';
INSERT INTO notification (id, user_id, event_kind, donation_id, scheduled_at, sent_at, created_at)
VALUES ('4e1b79cf-45a3-5cb5-8dca-28d0692c24a7', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'donation_received', '07d0e50d-8ee7-52ed-993f-abbe04707b3f', '2026-10-20 09:20:03+03', '2026-10-20 09:20:03+03', '2026-10-20 09:20:03+03');

-- донат #3: sergey_nikitin -> elena_sokolova, 500 RUB, paid
INSERT INTO payment_order (id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status, created_at)
VALUES ('9f271b80-8dc6-5787-9ba6-4496337c9cd2', '926b4e9a-1064-559e-bd35-644550b97d68', '926b4e9a-1064-559e-bd35-644550b97d68:seed-donation-3', 'donation', 'manual', 50000, 'RUB', 'pending', '2026-10-25 18:05:00+03');
INSERT INTO donation (payment_order_id, donor_id, author_id, message, is_anonymous, paid, created_at)
VALUES ('9f271b80-8dc6-5787-9ba6-4496337c9cd2', '926b4e9a-1064-559e-bd35-644550b97d68', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'На новый рюкзак для следующего похода :)', true, false, '2026-10-25 18:05:00+03');
INSERT INTO payment_attempt (id, payment_order_id, provider, external_transaction_id, status, charged_amount_minor, charged_currency, completed_at, created_at)
VALUES ('e68d8024-11c6-574d-b5fb-fad506477968', '9f271b80-8dc6-5787-9ba6-4496337c9cd2', 'mock', 'mock_tx_seed_3', 'succeeded', 50000, 'RUB', '2026-10-25 18:05:03+03', '2026-10-25 18:05:00+03');
UPDATE payment_order SET status = 'paid', paid_at = '2026-10-25 18:05:03+03', credited_attempt_id = 'e68d8024-11c6-574d-b5fb-fad506477968' WHERE id = '9f271b80-8dc6-5787-9ba6-4496337c9cd2';
UPDATE donation SET paid = true WHERE payment_order_id = '9f271b80-8dc6-5787-9ba6-4496337c9cd2';
INSERT INTO notification (id, user_id, event_kind, donation_id, scheduled_at, sent_at, created_at)
VALUES ('472849a8-a6c8-5391-8819-18dcf7572425', '2b24348d-73d4-503d-8b54-5820b4da94b2', 'donation_received', '9f271b80-8dc6-5787-9ba6-4496337c9cd2', '2026-10-25 18:05:03+03', '2026-10-25 18:05:03+03', '2026-10-25 18:05:03+03');

-- донат #4: maria_belova -> dmitry_volkov, 100 RUB, paid
INSERT INTO payment_order (id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status, created_at)
VALUES ('57fe660c-28d4-5f48-81fa-b3f728fb4e23', '7e470975-fe84-5670-9a25-19c4411ca8f6', '7e470975-fe84-5670-9a25-19c4411ca8f6:seed-donation-4', 'donation', 'manual', 10000, 'RUB', 'pending', '2026-10-26 20:30:00+03');
INSERT INTO donation (payment_order_id, donor_id, author_id, message, is_anonymous, paid, created_at)
VALUES ('57fe660c-28d4-5f48-81fa-b3f728fb4e23', '7e470975-fe84-5670-9a25-19c4411ca8f6', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', 'Ваш урок про три аккорда — супер!', false, false, '2026-10-26 20:30:00+03');
INSERT INTO payment_attempt (id, payment_order_id, provider, external_transaction_id, status, charged_amount_minor, charged_currency, completed_at, created_at)
VALUES ('14de85a5-6bab-5094-bb56-1de55c0620b8', '57fe660c-28d4-5f48-81fa-b3f728fb4e23', 'mock', 'mock_tx_seed_4', 'succeeded', 10000, 'RUB', '2026-10-26 20:30:03+03', '2026-10-26 20:30:00+03');
UPDATE payment_order SET status = 'paid', paid_at = '2026-10-26 20:30:03+03', credited_attempt_id = '14de85a5-6bab-5094-bb56-1de55c0620b8' WHERE id = '57fe660c-28d4-5f48-81fa-b3f728fb4e23';
UPDATE donation SET paid = true WHERE payment_order_id = '57fe660c-28d4-5f48-81fa-b3f728fb4e23';
INSERT INTO notification (id, user_id, event_kind, donation_id, scheduled_at, sent_at, created_at)
VALUES ('d631735a-6894-5af5-90f3-0655e343ceb5', '23497e59-94d8-59b5-ba9b-f4a0ddd3c880', 'donation_received', '57fe660c-28d4-5f48-81fa-b3f728fb4e23', '2026-10-26 20:30:03+03', '2026-10-26 20:30:03+03', '2026-10-26 20:30:03+03');

-- донат #5: ivan_petrov -> maxim_orlov, 200 RUB, paid
INSERT INTO payment_order (id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status, created_at)
VALUES ('28b71c76-c41a-5e9f-99fb-4613f32ddae6', '6bbf55c1-0e52-5387-91c1-a10750956d18', '6bbf55c1-0e52-5387-91c1-a10750956d18:seed-donation-5', 'donation', 'manual', 20000, 'RUB', 'pending', '2026-11-03 14:45:00+03');
INSERT INTO donation (payment_order_id, donor_id, author_id, message, is_anonymous, paid, created_at)
VALUES ('28b71c76-c41a-5e9f-99fb-4613f32ddae6', '6bbf55c1-0e52-5387-91c1-a10750956d18', '6b030622-ac23-5cab-8db2-707c04a38fe8', NULL, false, false, '2026-11-03 14:45:00+03');
INSERT INTO payment_attempt (id, payment_order_id, provider, external_transaction_id, status, charged_amount_minor, charged_currency, completed_at, created_at)
VALUES ('7c923986-7fe2-58e9-8e6c-bc5e5334569d', '28b71c76-c41a-5e9f-99fb-4613f32ddae6', 'mock', 'mock_tx_seed_5', 'succeeded', 20000, 'RUB', '2026-11-03 14:45:03+03', '2026-11-03 14:45:00+03');
UPDATE payment_order SET status = 'paid', paid_at = '2026-11-03 14:45:03+03', credited_attempt_id = '7c923986-7fe2-58e9-8e6c-bc5e5334569d' WHERE id = '28b71c76-c41a-5e9f-99fb-4613f32ddae6';
UPDATE donation SET paid = true WHERE payment_order_id = '28b71c76-c41a-5e9f-99fb-4613f32ddae6';
INSERT INTO notification (id, user_id, event_kind, donation_id, scheduled_at, sent_at, created_at)
VALUES ('12954690-c267-5650-84c5-fbd342d6f184', '6b030622-ac23-5cab-8db2-707c04a38fe8', 'donation_received', '28b71c76-c41a-5e9f-99fb-4613f32ddae6', '2026-11-03 14:45:03+03', '2026-11-03 14:45:03+03', '2026-11-03 14:45:03+03');

-- донат #6: olga_smirnova -> anna_kornilova, 250 RUB, pending
INSERT INTO payment_order (id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status, created_at)
VALUES ('64ebeb3a-2110-56e9-b372-be4830219000', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e:seed-donation-6', 'donation', 'manual', 25000, 'RUB', 'pending', '2026-11-06 11:10:00+03');
INSERT INTO donation (payment_order_id, donor_id, author_id, message, is_anonymous, paid, created_at)
VALUES ('64ebeb3a-2110-56e9-b372-be4830219000', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', '0b3adb2f-ede5-544d-83c1-9810168d00f1', 'С днём рождения блога!', false, false, '2026-11-06 11:10:00+03');
INSERT INTO payment_attempt (id, payment_order_id, provider, status, created_at)
VALUES ('f4b52c80-2620-5a4c-b37b-aea746a95a5a', '64ebeb3a-2110-56e9-b372-be4830219000', 'mock', 'created', '2026-11-06 11:10:00+03');

-- Подписки. Порядок: подписка pending -> заказ pending -> период -> успешная попытка -> заказ paid, подписка active.
-- подписка #1: ivan_petrov -> maxim_orlov (тариф «Сторонник», 500 RUB / мес), active
INSERT INTO subscription (id, user_id, billing_plan_id, status, started_at, created_at)
VALUES ('b1000001-0000-5000-8000-000000000001', '6bbf55c1-0e52-5387-91c1-a10750956d18', 'a1b2c3d4-1111-5222-8333-444455556662', 'pending', '2026-10-18 15:00:00+03', '2026-10-18 15:00:00+03');
INSERT INTO payment_order (id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status, created_at)
VALUES ('c1000001-0000-5000-8000-000000000001', '6bbf55c1-0e52-5387-91c1-a10750956d18', '6bbf55c1-0e52-5387-91c1-a10750956d18:seed-sub-1', 'subscription_period', 'manual', 50000, 'RUB', 'pending', '2026-10-18 15:00:00+03');
INSERT INTO subscription_period (payment_order_id, subscription_id, billing_plan_id, period_start, request_action, expected_current_tier_id, post_id, created_at)
VALUES ('c1000001-0000-5000-8000-000000000001', 'b1000001-0000-5000-8000-000000000001', 'a1b2c3d4-1111-5222-8333-444455556662', '2026-10-18 15:00:03+03', 'subscribe', NULL, NULL, '2026-10-18 15:00:00+03');
INSERT INTO payment_attempt (id, payment_order_id, provider, external_transaction_id, status, charged_amount_minor, charged_currency, completed_at, created_at)
VALUES ('d1000001-0000-5000-8000-000000000001', 'c1000001-0000-5000-8000-000000000001', 'mock', 'mock_tx_seed_sub_1', 'succeeded', 50000, 'RUB', '2026-10-18 15:00:03+03', '2026-10-18 15:00:00+03');
UPDATE payment_order SET status = 'paid', paid_at = '2026-10-18 15:00:03+03', credited_attempt_id = 'd1000001-0000-5000-8000-000000000001' WHERE id = 'c1000001-0000-5000-8000-000000000001';
UPDATE subscription SET status = 'active' WHERE id = 'b1000001-0000-5000-8000-000000000001';

-- подписка #2: olga_smirnova -> anna_kornilova (тариф «Друг студии», 300 RUB / мес), active
INSERT INTO subscription (id, user_id, billing_plan_id, status, started_at, created_at)
VALUES ('b1000002-0000-5000-8000-000000000002', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', 'a1b2c3d4-1111-5222-8333-444455556661', 'pending', '2026-10-25 11:00:00+03', '2026-10-25 11:00:00+03');
INSERT INTO payment_order (id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status, created_at)
VALUES ('c1000002-0000-5000-8000-000000000002', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e', '1f25eb88-5c3c-5b3e-9d3a-1a4c13a4fc5e:seed-sub-2', 'subscription_period', 'manual', 30000, 'RUB', 'pending', '2026-10-25 11:00:00+03');
INSERT INTO subscription_period (payment_order_id, subscription_id, billing_plan_id, period_start, request_action, expected_current_tier_id, post_id, created_at)
VALUES ('c1000002-0000-5000-8000-000000000002', 'b1000002-0000-5000-8000-000000000002', 'a1b2c3d4-1111-5222-8333-444455556661', '2026-10-25 11:00:03+03', 'subscribe', NULL, NULL, '2026-10-25 11:00:00+03');
INSERT INTO payment_attempt (id, payment_order_id, provider, external_transaction_id, status, charged_amount_minor, charged_currency, completed_at, created_at)
VALUES ('d1000002-0000-5000-8000-000000000002', 'c1000002-0000-5000-8000-000000000002', 'mock', 'mock_tx_seed_sub_2', 'succeeded', 30000, 'RUB', '2026-10-25 11:00:03+03', '2026-10-25 11:00:00+03');
UPDATE payment_order SET status = 'paid', paid_at = '2026-10-25 11:00:03+03', credited_attempt_id = 'd1000002-0000-5000-8000-000000000002' WHERE id = 'c1000002-0000-5000-8000-000000000002';
UPDATE subscription SET status = 'active' WHERE id = 'b1000002-0000-5000-8000-000000000002';