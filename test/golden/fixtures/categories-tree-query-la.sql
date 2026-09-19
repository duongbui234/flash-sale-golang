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


ALTER TABLE catalog.categories ENABLE TRIGGER ALL;

--
-- PostgreSQL database dump complete
--


