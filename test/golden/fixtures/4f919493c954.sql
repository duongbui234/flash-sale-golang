--
-- PostgreSQL database dump
--



SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Data for Name: categories; Type: TABLE DATA; Schema: catalog; Owner: root
--

SET SESSION AUTHORIZATION DEFAULT;

ALTER TABLE catalog.categories DISABLE TRIGGER ALL;

INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', 'Điện tử', 'dien-tu', NULL, 0, 0, NULL, true, '2026-06-08 15:43:43.445', '2026-06-08 15:43:43.445');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-716e-72ed-80cd-9e3ab35a97c1', 'Điện thoại', 'dien-thoai', NULL, 1, 0, '019ea7e7-70d7-77b2-9815-aee09d13ccde', true, '2026-06-08 15:43:43.472', '2026-06-08 15:43:43.472');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-7176-728b-b5a1-b1c3f825bf7a', 'iPhone', 'iphone', NULL, 2, 0, '019ea7e7-716e-72ed-80cd-9e3ab35a97c1', true, '2026-06-08 15:43:43.478', '2026-06-08 15:43:43.478');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-717b-73ca-a0a1-5a46c7fdc38b', 'Samsung', 'samsung', NULL, 2, 1, '019ea7e7-716e-72ed-80cd-9e3ab35a97c1', true, '2026-06-08 15:43:43.484', '2026-06-08 15:43:43.484');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-7180-7782-af16-cd81c607983d', 'Xiaomi', 'xiaomi', NULL, 2, 2, '019ea7e7-716e-72ed-80cd-9e3ab35a97c1', true, '2026-06-08 15:43:43.489', '2026-06-08 15:43:43.489');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-7185-77df-8430-365e1d0aa30c', 'Laptop', 'laptop', NULL, 1, 1, '019ea7e7-70d7-77b2-9815-aee09d13ccde', true, '2026-06-08 15:43:43.494', '2026-06-08 15:43:43.494');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-7189-7409-b5d9-e696f765568c', 'MacBook', 'macbook', NULL, 2, 0, '019ea7e7-7185-77df-8430-365e1d0aa30c', true, '2026-06-08 15:43:43.497', '2026-06-08 15:43:43.497');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-718d-72ed-a1ec-4eee8ddda68a', 'Dell', 'dell', NULL, 2, 1, '019ea7e7-7185-77df-8430-365e1d0aa30c', true, '2026-06-08 15:43:43.502', '2026-06-08 15:43:43.502');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-7191-72fb-bd5f-3d99dcb5ced4', 'Phụ kiện', 'phu-kien', NULL, 1, 2, '019ea7e7-70d7-77b2-9815-aee09d13ccde', true, '2026-06-08 15:43:43.506', '2026-06-08 15:43:43.506');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-7195-75cc-9bc3-60c3c52da896', 'Thời trang', 'thoi-trang', NULL, 0, 1, NULL, true, '2026-06-08 15:43:43.51', '2026-06-08 15:43:43.51');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-7198-70e1-aed3-d81f42b7bec6', 'Áo', 'ao', NULL, 1, 0, '019ea7e7-7195-75cc-9bc3-60c3c52da896', true, '2026-06-08 15:43:43.513', '2026-06-08 15:43:43.513');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-719c-7629-9643-65fd7a6ba7ce', 'Áo thun', 'ao-thun', NULL, 2, 0, '019ea7e7-7198-70e1-aed3-d81f42b7bec6', true, '2026-06-08 15:43:43.516', '2026-06-08 15:43:43.516');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-71a1-7545-92ab-8f0b973a08c5', 'Áo sơ mi', 'ao-so-mi', NULL, 2, 1, '019ea7e7-7198-70e1-aed3-d81f42b7bec6', true, '2026-06-08 15:43:43.521', '2026-06-08 15:43:43.521');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-71a4-77da-ae18-08d307046463', 'Quần', 'quan', NULL, 1, 1, '019ea7e7-7195-75cc-9bc3-60c3c52da896', true, '2026-06-08 15:43:43.525', '2026-06-08 15:43:43.525');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-71a8-7181-bf7b-4e273f5e3622', 'Giày', 'giay', NULL, 1, 2, '019ea7e7-7195-75cc-9bc3-60c3c52da896', true, '2026-06-08 15:43:43.528', '2026-06-08 15:43:43.528');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-71ac-707a-b357-70271552a14f', 'Gia dụng', 'gia-dung', NULL, 0, 2, NULL, true, '2026-06-08 15:43:43.532', '2026-06-08 15:43:43.532');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-71af-71bb-a8e5-f8c40d53abc0', 'Đồ bếp', 'do-bep', NULL, 1, 0, '019ea7e7-71ac-707a-b357-70271552a14f', true, '2026-06-08 15:43:43.535', '2026-06-08 15:43:43.535');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('019ea7e7-71b3-7687-b4bd-2ccd7ce3b581', 'Nội thất', 'noi-that', NULL, 1, 1, '019ea7e7-71ac-707a-b357-70271552a14f', true, '2026-06-08 15:43:43.539', '2026-06-08 15:43:43.539');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('5b1b0000-0000-7000-8000-000000000401', 'Seed 1b Có icon', 'seed-1b-co-icon', 'https://picsum.photos/seed/5b1b-cat-401/64/64', 0, 3, NULL, true, '2026-09-19 09:00:00.401', '2026-09-19 09:00:00.401');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('5b1b0000-0000-7000-8000-000000000402', 'Seed 1b Đã tắt', 'seed-1b-da-tat', NULL, 1, 0, '5b1b0000-0000-7000-8000-000000000401', false, '2026-09-19 09:00:00.402', '2026-09-19 09:00:00.402');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('5b1b0000-0000-7000-8000-000000000403', 'Seed 1b Sâu tầng 1', 'seed-1b-sau-tang-1', NULL, 0, 4, NULL, true, '2026-09-19 09:00:00.403', '2026-09-19 09:00:00.403');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('5b1b0000-0000-7000-8000-000000000404', 'Seed 1b Sâu tầng 2', 'seed-1b-sau-tang-2', NULL, 1, 0, '5b1b0000-0000-7000-8000-000000000403', true, '2026-09-19 09:00:00.404', '2026-09-19 09:00:00.404');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('5b1b0000-0000-7000-8000-000000000405', 'Seed 1b Sâu tầng 3', 'seed-1b-sau-tang-3', NULL, 2, 0, '5b1b0000-0000-7000-8000-000000000404', true, '2026-09-19 09:00:00.405', '2026-09-19 09:00:00.405');
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES ('5b1b0000-0000-7000-8000-000000000406', 'Seed 1b Sâu tầng 4', 'seed-1b-sau-tang-4', NULL, 3, 0, '5b1b0000-0000-7000-8000-000000000405', true, '2026-09-19 09:00:00.406', '2026-09-19 09:00:00.406');


ALTER TABLE catalog.categories ENABLE TRIGGER ALL;

--
-- Data for Name: category_closures; Type: TABLE DATA; Schema: catalog; Owner: root
--

ALTER TABLE catalog.category_closures DISABLE TRIGGER ALL;

INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000401', '5b1b0000-0000-7000-8000-000000000401', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000402', '5b1b0000-0000-7000-8000-000000000402', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000401', '5b1b0000-0000-7000-8000-000000000402', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000403', '5b1b0000-0000-7000-8000-000000000403', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000404', '5b1b0000-0000-7000-8000-000000000404', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000403', '5b1b0000-0000-7000-8000-000000000404', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000405', '5b1b0000-0000-7000-8000-000000000405', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000404', '5b1b0000-0000-7000-8000-000000000405', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000403', '5b1b0000-0000-7000-8000-000000000405', 2);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000406', '5b1b0000-0000-7000-8000-000000000406', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000405', '5b1b0000-0000-7000-8000-000000000406', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000404', '5b1b0000-0000-7000-8000-000000000406', 2);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('5b1b0000-0000-7000-8000-000000000403', '5b1b0000-0000-7000-8000-000000000406', 3);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', '019ea7e7-70d7-77b2-9815-aee09d13ccde', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-716e-72ed-80cd-9e3ab35a97c1', '019ea7e7-716e-72ed-80cd-9e3ab35a97c1', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', '019ea7e7-716e-72ed-80cd-9e3ab35a97c1', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7176-728b-b5a1-b1c3f825bf7a', '019ea7e7-7176-728b-b5a1-b1c3f825bf7a', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-716e-72ed-80cd-9e3ab35a97c1', '019ea7e7-7176-728b-b5a1-b1c3f825bf7a', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', '019ea7e7-7176-728b-b5a1-b1c3f825bf7a', 2);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-717b-73ca-a0a1-5a46c7fdc38b', '019ea7e7-717b-73ca-a0a1-5a46c7fdc38b', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-716e-72ed-80cd-9e3ab35a97c1', '019ea7e7-717b-73ca-a0a1-5a46c7fdc38b', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', '019ea7e7-717b-73ca-a0a1-5a46c7fdc38b', 2);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7180-7782-af16-cd81c607983d', '019ea7e7-7180-7782-af16-cd81c607983d', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-716e-72ed-80cd-9e3ab35a97c1', '019ea7e7-7180-7782-af16-cd81c607983d', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', '019ea7e7-7180-7782-af16-cd81c607983d', 2);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7185-77df-8430-365e1d0aa30c', '019ea7e7-7185-77df-8430-365e1d0aa30c', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', '019ea7e7-7185-77df-8430-365e1d0aa30c', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7189-7409-b5d9-e696f765568c', '019ea7e7-7189-7409-b5d9-e696f765568c', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7185-77df-8430-365e1d0aa30c', '019ea7e7-7189-7409-b5d9-e696f765568c', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', '019ea7e7-7189-7409-b5d9-e696f765568c', 2);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-718d-72ed-a1ec-4eee8ddda68a', '019ea7e7-718d-72ed-a1ec-4eee8ddda68a', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7185-77df-8430-365e1d0aa30c', '019ea7e7-718d-72ed-a1ec-4eee8ddda68a', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', '019ea7e7-718d-72ed-a1ec-4eee8ddda68a', 2);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7191-72fb-bd5f-3d99dcb5ced4', '019ea7e7-7191-72fb-bd5f-3d99dcb5ced4', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', '019ea7e7-7191-72fb-bd5f-3d99dcb5ced4', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7195-75cc-9bc3-60c3c52da896', '019ea7e7-7195-75cc-9bc3-60c3c52da896', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7198-70e1-aed3-d81f42b7bec6', '019ea7e7-7198-70e1-aed3-d81f42b7bec6', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7195-75cc-9bc3-60c3c52da896', '019ea7e7-7198-70e1-aed3-d81f42b7bec6', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-719c-7629-9643-65fd7a6ba7ce', '019ea7e7-719c-7629-9643-65fd7a6ba7ce', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7198-70e1-aed3-d81f42b7bec6', '019ea7e7-719c-7629-9643-65fd7a6ba7ce', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7195-75cc-9bc3-60c3c52da896', '019ea7e7-719c-7629-9643-65fd7a6ba7ce', 2);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-71a1-7545-92ab-8f0b973a08c5', '019ea7e7-71a1-7545-92ab-8f0b973a08c5', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7198-70e1-aed3-d81f42b7bec6', '019ea7e7-71a1-7545-92ab-8f0b973a08c5', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7195-75cc-9bc3-60c3c52da896', '019ea7e7-71a1-7545-92ab-8f0b973a08c5', 2);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-71a4-77da-ae18-08d307046463', '019ea7e7-71a4-77da-ae18-08d307046463', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7195-75cc-9bc3-60c3c52da896', '019ea7e7-71a4-77da-ae18-08d307046463', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-71a8-7181-bf7b-4e273f5e3622', '019ea7e7-71a8-7181-bf7b-4e273f5e3622', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-7195-75cc-9bc3-60c3c52da896', '019ea7e7-71a8-7181-bf7b-4e273f5e3622', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-71ac-707a-b357-70271552a14f', '019ea7e7-71ac-707a-b357-70271552a14f', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-71af-71bb-a8e5-f8c40d53abc0', '019ea7e7-71af-71bb-a8e5-f8c40d53abc0', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-71ac-707a-b357-70271552a14f', '019ea7e7-71af-71bb-a8e5-f8c40d53abc0', 1);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-71b3-7687-b4bd-2ccd7ce3b581', '019ea7e7-71b3-7687-b4bd-2ccd7ce3b581', 0);
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES ('019ea7e7-71ac-707a-b357-70271552a14f', '019ea7e7-71b3-7687-b4bd-2ccd7ce3b581', 1);


ALTER TABLE catalog.category_closures ENABLE TRIGGER ALL;

--
-- PostgreSQL database dump complete
--


