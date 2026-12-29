--
-- PostgreSQL database dump
--




--
-- Name: catalog; Type: SCHEMA; Schema: -; Owner: root
--

CREATE SCHEMA catalog;



--
-- Name: iam; Type: SCHEMA; Schema: -; Owner: root
--

CREATE SCHEMA iam;



--
-- Name: marketing; Type: SCHEMA; Schema: -; Owner: root
--

CREATE SCHEMA marketing;



--
-- Name: platform; Type: SCHEMA; Schema: -; Owner: root
--

CREATE SCHEMA platform;



--
-- Name: public; Type: SCHEMA; Schema: -; Owner: pg_database_owner
--




--
-- Name: SCHEMA public; Type: COMMENT; Schema: -; Owner: pg_database_owner
--

COMMENT ON SCHEMA public IS 'standard public schema';


--
-- Name: search; Type: SCHEMA; Schema: -; Owner: root
--

CREATE SCHEMA search;



--
-- Name: trading; Type: SCHEMA; Schema: -; Owner: root
--

CREATE SCHEMA trading;



--
-- Name: unaccent; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS unaccent WITH SCHEMA public;


--
-- Name: EXTENSION unaccent; Type: COMMENT; Schema: -; Owner: 
--

COMMENT ON EXTENSION unaccent IS 'text search dictionary that removes accents';


--
-- Name: LedgerChangeType; Type: TYPE; Schema: catalog; Owner: root
--

CREATE TYPE catalog."LedgerChangeType" AS ENUM (
    'RESERVE',
    'RELEASE',
    'COMMIT',
    'ADJUST',
    'RESTOCK'
);



--
-- Name: ReviewStatus; Type: TYPE; Schema: catalog; Owner: root
--

CREATE TYPE catalog."ReviewStatus" AS ENUM (
    'PUBLISHED',
    'FLAGGED',
    'HIDDEN',
    'REMOVED'
);



--
-- Name: ApplicationStatus; Type: TYPE; Schema: iam; Owner: root
--

CREATE TYPE iam."ApplicationStatus" AS ENUM (
    'PENDING',
    'APPROVED',
    'REJECTED'
);



--
-- Name: Role; Type: TYPE; Schema: iam; Owner: root
--

CREATE TYPE iam."Role" AS ENUM (
    'ADMIN',
    'SELLER',
    'USER'
);



--
-- Name: CouponKind; Type: TYPE; Schema: marketing; Owner: root
--

CREATE TYPE marketing."CouponKind" AS ENUM (
    'DISCOUNT',
    'SHIPPING'
);



--
-- Name: DiscountType; Type: TYPE; Schema: marketing; Owner: root
--

CREATE TYPE marketing."DiscountType" AS ENUM (
    'PERCENTAGE',
    'FIXED_AMOUNT'
);



--
-- Name: FlashSaleCampaignStatus; Type: TYPE; Schema: marketing; Owner: root
--

CREATE TYPE marketing."FlashSaleCampaignStatus" AS ENUM (
    'DRAFT',
    'SCHEDULED',
    'PRE_WARMING',
    'ACTIVE',
    'ENDED',
    'CANCELLED'
);



--
-- Name: FileStatus; Type: TYPE; Schema: platform; Owner: root
--

CREATE TYPE platform."FileStatus" AS ENUM (
    'PENDING',
    'COMPLETED',
    'FAILED'
);



--
-- Name: IdempotencyStatus; Type: TYPE; Schema: platform; Owner: root
--

CREATE TYPE platform."IdempotencyStatus" AS ENUM (
    'IN_PROGRESS',
    'COMPLETED'
);



--
-- Name: NotificationChannel; Type: TYPE; Schema: platform; Owner: root
--

CREATE TYPE platform."NotificationChannel" AS ENUM (
    'IN_APP',
    'EMAIL',
    'SOCKET'
);



--
-- Name: NotificationType; Type: TYPE; Schema: platform; Owner: root
--

CREATE TYPE platform."NotificationType" AS ENUM (
    'ORDER_PLACED',
    'ORDER_PAID',
    'ORDER_SHIPPED',
    'ORDER_DELIVERED',
    'ORDER_CANCELLED',
    'PAYMENT_FAILED',
    'REFUND_REQUESTED',
    'REFUND_APPROVED',
    'SELLER_APPLICATION_APPROVED',
    'SELLER_APPLICATION_REJECTED',
    'SELLER_NEW_ORDER',
    'FLASH_SALE_REMINDER',
    'FLASH_SALE_CHECKOUT_READY',
    'REVIEW_REMINDER',
    'REVIEW_CREATED_SELLER',
    'REVIEW_REPLIED_BUYER',
    'REVIEW_FLAGGED_ADMIN'
);



--
-- Name: OutboxStatus; Type: TYPE; Schema: platform; Owner: root
--

CREATE TYPE platform."OutboxStatus" AS ENUM (
    'PENDING',
    'PUBLISHED',
    'FAILED'
);



--
-- Name: CartStatus; Type: TYPE; Schema: trading; Owner: root
--

CREATE TYPE trading."CartStatus" AS ENUM (
    'ACTIVE',
    'CONVERTED',
    'CHECKOUT',
    'ABANDONED'
);



--
-- Name: OrderStatus; Type: TYPE; Schema: trading; Owner: root
--

CREATE TYPE trading."OrderStatus" AS ENUM (
    'PENDING',
    'PAID',
    'PROCESSING',
    'SHIPPED',
    'DELIVERED',
    'CANCELLED',
    'REFUNDED',
    'COMPLETED'
);



--
-- Name: PaymentProvider; Type: TYPE; Schema: trading; Owner: root
--

CREATE TYPE trading."PaymentProvider" AS ENUM (
    'VNPAY',
    'MOCK',
    'MOMO'
);



--
-- Name: PaymentStatus; Type: TYPE; Schema: trading; Owner: root
--

CREATE TYPE trading."PaymentStatus" AS ENUM (
    'PENDING',
    'COMPLETED',
    'FAILED',
    'EXPIRED',
    'REFUNDED'
);



--
-- Name: PaymentTransactionStatus; Type: TYPE; Schema: trading; Owner: root
--

CREATE TYPE trading."PaymentTransactionStatus" AS ENUM (
    'PENDING',
    'SUCCESS',
    'FAILED'
);



--
-- Name: PaymentTransactionType; Type: TYPE; Schema: trading; Owner: root
--

CREATE TYPE trading."PaymentTransactionType" AS ENUM (
    'CHARGE',
    'WEBHOOK',
    'REFUND'
);



--
-- Name: RefundReasonCode; Type: TYPE; Schema: trading; Owner: root
--

CREATE TYPE trading."RefundReasonCode" AS ENUM (
    'WRONG_ITEM',
    'DAMAGED',
    'NOT_AS_DESCRIBED',
    'QUALITY_ISSUE',
    'OTHER'
);



--
-- Name: RefundRequestStatus; Type: TYPE; Schema: trading; Owner: root
--

CREATE TYPE trading."RefundRequestStatus" AS ENUM (
    'PENDING',
    'APPROVED',
    'REJECTED',
    'CANCELLED'
);



--
-- Name: SagaStatus; Type: TYPE; Schema: trading; Owner: root
--

CREATE TYPE trading."SagaStatus" AS ENUM (
    'RUNNING',
    'COMPLETED',
    'COMPENSATING',
    'COMPENSATED',
    'FAILED'
);



--
-- Name: immutable_unaccent(text); Type: FUNCTION; Schema: catalog; Owner: root
--

CREATE FUNCTION catalog.immutable_unaccent(text) RETURNS text
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
    AS $_$ SELECT unaccent('public.unaccent', $1) $_$;



--
-- Name: uuid_generate_v7(); Type: FUNCTION; Schema: public; Owner: root
--

CREATE FUNCTION public.uuid_generate_v7() RETURNS uuid
    LANGUAGE plpgsql PARALLEL SAFE
    AS $$
DECLARE
  uuid_bytes bytea;
BEGIN
  -- Bắt đầu với 16 byte ngẫu nhiên (Postgres 13+ built-in, không cần pgcrypto)
  uuid_bytes = uuid_send(gen_random_uuid());

  -- Overlay 6 byte đầu bằng Unix timestamp millisecond (48-bit big-endian).
  -- int8send() trả về 8 byte, lấy 6 byte cuối (FROM 3) → 48-bit timestamp.
  uuid_bytes = overlay(
    uuid_bytes
    placing substring(int8send((extract(epoch from clock_timestamp()) * 1000)::bigint) FROM 3)
    from 1 for 6
  );

  -- Set version bits = 7 (0111) trong upper 4 bits của byte 6 (0-indexed).
  -- Mask & 15 (0x0F) giữ lower 4 bits, OR | 112 (0x70 = 01110000) set version.
  uuid_bytes = set_byte(uuid_bytes, 6, ((get_byte(uuid_bytes, 6) & 15) | 112));

  -- Set variant bits = 10xx trong upper 2 bits của byte 8 (0-indexed).
  -- Mask & 63 (0x3F) giữ lower 6 bits, OR | 128 (0x80 = 10000000) set variant.
  uuid_bytes = set_byte(uuid_bytes, 8, ((get_byte(uuid_bytes, 8) & 63) | 128));

  RETURN encode(uuid_bytes, 'hex')::uuid;
END;
$$;



--
-- Name: FUNCTION uuid_generate_v7(); Type: COMMENT; Schema: public; Owner: root
--

COMMENT ON FUNCTION public.uuid_generate_v7() IS 'UUID v7 (RFC 9562) generator — time-ordered, 48-bit Unix timestamp millisecond + 74-bit random. Replace với uuidv7() built-in khi nâng Postgres 18+.';




--
-- Name: attribute_values; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.attribute_values (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    attribute_id uuid NOT NULL,
    value text NOT NULL,
    "position" integer DEFAULT 0 NOT NULL
);



--
-- Name: categories; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.categories (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name text NOT NULL,
    slug text NOT NULL,
    icon_url text,
    level integer DEFAULT 0 NOT NULL,
    "position" integer DEFAULT 0 NOT NULL,
    parent_id uuid,
    is_active boolean DEFAULT true NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL
);



--
-- Name: category_closures; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.category_closures (
    ancestor_id uuid NOT NULL,
    descendant_id uuid NOT NULL,
    depth integer NOT NULL
);



--
-- Name: inventories; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.inventories (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    sku_id uuid NOT NULL,
    total_stock integer DEFAULT 0 NOT NULL,
    reserved_stock integer DEFAULT 0 NOT NULL,
    is_flash_sale boolean DEFAULT false NOT NULL,
    flash_sale_stock integer DEFAULT 0 NOT NULL,
    flash_sale_reserved integer DEFAULT 0 NOT NULL,
    flash_sale_sold integer DEFAULT 0 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL
);



--
-- Name: inventory_ledger; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.inventory_ledger (
    id bigint NOT NULL,
    sku_id uuid NOT NULL,
    warehouse_id uuid,
    change_type catalog."LedgerChangeType" NOT NULL,
    delta integer NOT NULL,
    balance_after integer NOT NULL,
    order_id uuid,
    actor_id text NOT NULL,
    reason text,
    idempotency_key text NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);



--
-- Name: inventory_ledger_id_seq; Type: SEQUENCE; Schema: catalog; Owner: root
--

CREATE SEQUENCE catalog.inventory_ledger_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;



--
-- Name: inventory_ledger_id_seq; Type: SEQUENCE OWNED BY; Schema: catalog; Owner: root
--

ALTER SEQUENCE catalog.inventory_ledger_id_seq OWNED BY catalog.inventory_ledger.id;


--
-- Name: product_attributes; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.product_attributes (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    product_id uuid NOT NULL,
    name text NOT NULL,
    "position" integer DEFAULT 0 NOT NULL
);



--
-- Name: product_images; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.product_images (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    product_id uuid NOT NULL,
    url text NOT NULL,
    alt text,
    "position" integer DEFAULT 0 NOT NULL,
    is_main boolean DEFAULT false NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL
);



--
-- Name: product_reviews; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.product_reviews (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    product_id uuid NOT NULL,
    order_id uuid NOT NULL,
    order_item_id uuid NOT NULL,
    user_id uuid NOT NULL,
    shop_id uuid NOT NULL,
    rating integer NOT NULL,
    comment text,
    images jsonb DEFAULT '[]'::jsonb NOT NULL,
    video_url text,
    status catalog."ReviewStatus" DEFAULT 'PUBLISHED'::catalog."ReviewStatus" NOT NULL,
    is_verified boolean DEFAULT true NOT NULL,
    profanity_hits jsonb,
    seller_reply text,
    seller_reply_at timestamp(3) without time zone,
    helpful_count integer DEFAULT 0 NOT NULL,
    edited_at timestamp(3) without time zone,
    edit_count integer DEFAULT 0 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL,
    deleted_at timestamp(3) without time zone,
    CONSTRAINT product_reviews_rating_check CHECK (((rating >= 1) AND (rating <= 5)))
);



--
-- Name: product_skus; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.product_skus (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    product_id uuid NOT NULL,
    sku text NOT NULL,
    price numeric(19,4) NOT NULL,
    original_price numeric(19,4) NOT NULL,
    currency_code text DEFAULT 'VND'::text NOT NULL,
    attributes jsonb NOT NULL,
    status integer DEFAULT 1 NOT NULL,
    sold_count integer DEFAULT 0 NOT NULL
);



--
-- Name: product_view; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.product_view (
    id uuid NOT NULL,
    name text NOT NULL,
    status integer NOT NULL,
    deleted integer DEFAULT 0 NOT NULL,
    shop_id uuid NOT NULL,
    shop_name text NOT NULL,
    category_id uuid,
    min_price numeric(19,4),
    max_price numeric(19,4),
    total_stock integer DEFAULT 0 NOT NULL,
    sku_count integer DEFAULT 0 NOT NULL,
    avg_rating numeric(3,2),
    review_count integer DEFAULT 0 NOT NULL,
    is_flash_sale boolean DEFAULT false NOT NULL,
    flash_sale_price numeric(19,4),
    flash_sale_stock integer,
    created_at timestamp(3) without time zone NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL,
    viewed_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    search_vector tsvector GENERATED ALWAYS AS (to_tsvector('simple'::regconfig, ((catalog.immutable_unaccent(COALESCE(name, ''::text)) || ' '::text) || catalog.immutable_unaccent(COALESCE(shop_name, ''::text))))) STORED,
    slug text,
    description text,
    thumbnail_url text,
    sold_count integer DEFAULT 0 NOT NULL,
    sku_attributes jsonb,
    category_path uuid[] DEFAULT ARRAY[]::uuid[] NOT NULL
);



--
-- Name: products; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.products (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    shop_id uuid NOT NULL,
    category_id uuid,
    name text NOT NULL,
    description text,
    status integer DEFAULT 1 NOT NULL,
    deleted integer DEFAULT 0 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL,
    deleted_at timestamp(3) without time zone,
    avg_rating numeric(3,2),
    rating_updated_at timestamp(3) without time zone,
    review_count integer DEFAULT 0 NOT NULL,
    star_distribution jsonb DEFAULT '{"1": 0, "2": 0, "3": 0, "4": 0, "5": 0}'::jsonb NOT NULL,
    slug text NOT NULL,
    sold_count integer DEFAULT 0 NOT NULL
);



--
-- Name: review_reports; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.review_reports (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    review_id uuid NOT NULL,
    reporter_id uuid NOT NULL,
    reason text NOT NULL,
    detail text,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);



--
-- Name: review_votes; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.review_votes (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    review_id uuid NOT NULL,
    user_id uuid NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);



--
-- Name: shops; Type: TABLE; Schema: catalog; Owner: root
--

CREATE TABLE catalog.shops (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    owner_id uuid NOT NULL,
    name text NOT NULL,
    description text,
    logo_url text,
    status integer DEFAULT 1 NOT NULL,
    deleted integer DEFAULT 0 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL
);



--
-- Name: permissions; Type: TABLE; Schema: iam; Owner: root
--

CREATE TABLE iam.permissions (
    id integer NOT NULL,
    key text NOT NULL,
    description text,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);



--
-- Name: permissions_id_seq; Type: SEQUENCE; Schema: iam; Owner: root
--

CREATE SEQUENCE iam.permissions_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;



--
-- Name: permissions_id_seq; Type: SEQUENCE OWNED BY; Schema: iam; Owner: root
--

ALTER SEQUENCE iam.permissions_id_seq OWNED BY iam.permissions.id;


--
-- Name: role_permissions; Type: TABLE; Schema: iam; Owner: root
--

CREATE TABLE iam.role_permissions (
    id integer NOT NULL,
    role iam."Role" NOT NULL,
    permission_id integer NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);



--
-- Name: role_permissions_id_seq; Type: SEQUENCE; Schema: iam; Owner: root
--

CREATE SEQUENCE iam.role_permissions_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;



--
-- Name: role_permissions_id_seq; Type: SEQUENCE OWNED BY; Schema: iam; Owner: root
--

ALTER SEQUENCE iam.role_permissions_id_seq OWNED BY iam.role_permissions.id;


--
-- Name: seller_applications; Type: TABLE; Schema: iam; Owner: root
--

CREATE TABLE iam.seller_applications (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    user_id uuid NOT NULL,
    shop_name text NOT NULL,
    description text,
    tax_code text,
    status iam."ApplicationStatus" DEFAULT 'PENDING'::iam."ApplicationStatus" NOT NULL,
    reject_reason text,
    reviewed_by uuid,
    reviewed_at timestamp(3) without time zone,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL
);



--
-- Name: users; Type: TABLE; Schema: iam; Owner: root
--

CREATE TABLE iam.users (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    email text NOT NULL,
    password text NOT NULL,
    name text,
    phone text,
    avatar text,
    role iam."Role" DEFAULT 'USER'::iam."Role" NOT NULL,
    status integer DEFAULT 1 NOT NULL,
    deleted integer DEFAULT 0 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL
);



--
-- Name: campaigns; Type: TABLE; Schema: marketing; Owner: root
--

CREATE TABLE marketing.campaigns (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name text NOT NULL,
    description text,
    start_date timestamp(3) without time zone NOT NULL,
    end_date timestamp(3) without time zone NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    deleted integer DEFAULT 0 NOT NULL
);



--
-- Name: coupons; Type: TABLE; Schema: marketing; Owner: root
--

CREATE TABLE marketing.coupons (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    campaign_id uuid NOT NULL,
    code text NOT NULL,
    type marketing."DiscountType" NOT NULL,
    discount_value numeric(19,4) NOT NULL,
    min_order_value numeric(19,4),
    max_discount numeric(19,4),
    usage_limit integer DEFAULT 0 NOT NULL,
    usage_count integer DEFAULT 0 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    deleted integer DEFAULT 0 NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    kind marketing."CouponKind" DEFAULT 'DISCOUNT'::marketing."CouponKind" NOT NULL,
    per_user_limit integer DEFAULT 1 NOT NULL,
    shop_id uuid,
    updated_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    version integer DEFAULT 0 NOT NULL,
    CONSTRAINT chk_shipping_no_shop CHECK ((NOT ((kind = 'SHIPPING'::marketing."CouponKind") AND (shop_id IS NOT NULL)))),
    CONSTRAINT chk_usage_count_lte_limit CHECK (((usage_limit = 0) OR (usage_count <= usage_limit)))
);



--
-- Name: flash_sale_campaigns; Type: TABLE; Schema: marketing; Owner: root
--

CREATE TABLE marketing.flash_sale_campaigns (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name text NOT NULL,
    slug text NOT NULL,
    start_time timestamp(3) without time zone NOT NULL,
    end_time timestamp(3) without time zone NOT NULL,
    status marketing."FlashSaleCampaignStatus" DEFAULT 'DRAFT'::marketing."FlashSaleCampaignStatus" NOT NULL,
    max_user_per_sku integer DEFAULT 1 NOT NULL,
    queue_batch_size integer DEFAULT 50 NOT NULL,
    queue_interval_ms integer DEFAULT 5000 NOT NULL,
    created_by uuid,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL,
    CONSTRAINT flash_sale_campaigns_max_user_positive_chk CHECK ((max_user_per_sku >= 1)),
    CONSTRAINT flash_sale_campaigns_queue_batch_size_positive_chk CHECK ((queue_batch_size > 0)),
    CONSTRAINT flash_sale_campaigns_queue_interval_positive_chk CHECK ((queue_interval_ms >= 1000)),
    CONSTRAINT flash_sale_campaigns_time_range_chk CHECK ((start_time < end_time))
);



--
-- Name: flash_sale_items; Type: TABLE; Schema: marketing; Owner: root
--

CREATE TABLE marketing.flash_sale_items (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    campaign_id uuid NOT NULL,
    sku_id uuid NOT NULL,
    flash_sale_price numeric(19,4) NOT NULL,
    allocated_stock integer NOT NULL,
    sold_count integer DEFAULT 0 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL,
    CONSTRAINT flash_sale_items_allocated_stock_nonneg_chk CHECK ((allocated_stock >= 0)),
    CONSTRAINT flash_sale_items_price_positive_chk CHECK ((flash_sale_price > (0)::numeric)),
    CONSTRAINT flash_sale_items_sold_count_nonneg_chk CHECK ((sold_count >= 0)),
    CONSTRAINT flash_sale_items_sold_le_allocated_chk CHECK ((sold_count <= allocated_stock))
);



--
-- Name: payment_discounts; Type: TABLE; Schema: marketing; Owner: root
--

CREATE TABLE marketing.payment_discounts (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    group_id uuid NOT NULL,
    coupon_id uuid NOT NULL,
    coupon_code text NOT NULL,
    coupon_kind marketing."CouponKind" NOT NULL,
    shop_id uuid,
    discount_amount numeric(19,4) NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT chk_payment_discount_nonneg CHECK ((discount_amount >= (0)::numeric))
);



--
-- Name: voucher_wallets; Type: TABLE; Schema: marketing; Owner: root
--

CREATE TABLE marketing.voucher_wallets (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    user_id uuid NOT NULL,
    coupon_id uuid NOT NULL,
    claimed_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    used_at timestamp(3) without time zone,
    order_group_id uuid,
    expires_at timestamp(3) without time zone NOT NULL
);



--
-- Name: audit_logs; Type: TABLE; Schema: platform; Owner: root
--

CREATE TABLE platform.audit_logs (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    user_id uuid,
    action text NOT NULL,
    entity_type text NOT NULL,
    entity_id text NOT NULL,
    old_value jsonb,
    new_value jsonb,
    ip_address text,
    user_agent text,
    correlation_id text,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);



--
-- Name: email_delivery_logs; Type: TABLE; Schema: platform; Owner: root
--

CREATE TABLE platform.email_delivery_logs (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    notification_id uuid,
    to_email character varying(320) NOT NULL,
    subject character varying(500) NOT NULL,
    status character varying(32) NOT NULL,
    provider_id character varying(128),
    error_message text,
    attempts integer DEFAULT 0 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL,
    html text,
    next_attempt_at timestamp(3) without time zone
);



--
-- Name: feature_flags; Type: TABLE; Schema: platform; Owner: root
--

CREATE TABLE platform.feature_flags (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(64) NOT NULL,
    description text,
    enabled boolean DEFAULT false NOT NULL,
    rollout_percentage integer DEFAULT 0 NOT NULL,
    allowed_user_ids text[] DEFAULT ARRAY[]::text[],
    allowed_roles text[] DEFAULT ARRAY[]::text[],
    client_visible boolean DEFAULT false NOT NULL,
    kill_switch boolean DEFAULT false NOT NULL,
    version integer DEFAULT 1 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL,
    created_by_id uuid NOT NULL,
    updated_by_id uuid NOT NULL,
    CONSTRAINT feature_flags_name_format_check CHECK (((name)::text ~ '^[a-z][a-z0-9_]{2,63}$'::text)),
    CONSTRAINT feature_flags_rollout_percentage_check CHECK (((rollout_percentage >= 0) AND (rollout_percentage <= 100)))
);



--
-- Name: TABLE feature_flags; Type: COMMENT; Schema: platform; Owner: root
--

COMMENT ON TABLE platform.feature_flags IS 'Feature flag definitions — PG source of truth, Redis cache layer';


--
-- Name: COLUMN feature_flags.kill_switch; Type: COMMENT; Schema: platform; Owner: root
--

COMMENT ON COLUMN platform.feature_flags.kill_switch IS 'Critical flag tag — toggle triggers alert via metrics';


--
-- Name: COLUMN feature_flags.version; Type: COMMENT; Schema: platform; Owner: root
--

COMMENT ON COLUMN platform.feature_flags.version IS 'Optimistic lock for concurrent admin updates';


--
-- Name: file_objects; Type: TABLE; Schema: platform; Owner: root
--

CREATE TABLE platform.file_objects (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    checksum text NOT NULL,
    bucket text NOT NULL,
    folder text NOT NULL,
    object_key text NOT NULL,
    original_name text NOT NULL,
    mime_type text NOT NULL,
    size integer DEFAULT 0 NOT NULL,
    width integer DEFAULT 0 NOT NULL,
    height integer DEFAULT 0 NOT NULL,
    ref_count integer DEFAULT 0 NOT NULL,
    status platform."FileStatus" DEFAULT 'PENDING'::platform."FileStatus" NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);



--
-- Name: file_references; Type: TABLE; Schema: platform; Owner: root
--

CREATE TABLE platform.file_references (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    file_id uuid NOT NULL,
    entity_type integer NOT NULL,
    entity_id text NOT NULL,
    uploaded_by uuid NOT NULL,
    deleted_by uuid,
    deleted integer DEFAULT 0 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    deleted_at timestamp(3) without time zone
);



--
-- Name: idempotency_keys; Type: TABLE; Schema: platform; Owner: root
--

CREATE TABLE platform.idempotency_keys (
    key text NOT NULL,
    user_id uuid NOT NULL,
    endpoint text NOT NULL,
    method text DEFAULT 'POST'::text NOT NULL,
    request_hash bytea NOT NULL,
    status platform."IdempotencyStatus" DEFAULT 'IN_PROGRESS'::platform."IdempotencyStatus" NOT NULL,
    status_code integer,
    response_body jsonb,
    locked_at timestamp(3) without time zone,
    completed_at timestamp(3) without time zone,
    expires_at timestamp(3) without time zone NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);



--
-- Name: notification_preferences; Type: TABLE; Schema: platform; Owner: root
--

CREATE TABLE platform.notification_preferences (
    user_id uuid NOT NULL,
    type platform."NotificationType" NOT NULL,
    channel platform."NotificationChannel" NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL
);



--
-- Name: notifications; Type: TABLE; Schema: platform; Owner: root
--

CREATE TABLE platform.notifications (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    user_id uuid NOT NULL,
    type platform."NotificationType" NOT NULL,
    title character varying(255) NOT NULL,
    body text NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    is_read boolean DEFAULT false NOT NULL,
    read_at timestamp(3) without time zone,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    event_id text NOT NULL
);



--
-- Name: outbox_events; Type: TABLE; Schema: platform; Owner: root
--

CREATE TABLE platform.outbox_events (
    id bigint NOT NULL,
    aggregate_type text NOT NULL,
    aggregate_id text NOT NULL,
    event_type text NOT NULL,
    payload jsonb NOT NULL,
    trace_context jsonb,
    status platform."OutboxStatus" DEFAULT 'PENDING'::platform."OutboxStatus" NOT NULL,
    retry_count integer DEFAULT 0 NOT NULL,
    max_retries integer DEFAULT 5 NOT NULL,
    last_error text,
    next_retry_at timestamp(3) without time zone,
    published_at timestamp(3) without time zone,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);



--
-- Name: outbox_events_id_seq; Type: SEQUENCE; Schema: platform; Owner: root
--

CREATE SEQUENCE platform.outbox_events_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;



--
-- Name: outbox_events_id_seq; Type: SEQUENCE OWNED BY; Schema: platform; Owner: root
--

ALTER SEQUENCE platform.outbox_events_id_seq OWNED BY platform.outbox_events.id;


--
-- Name: processed_events; Type: TABLE; Schema: platform; Owner: root
--

CREATE TABLE platform.processed_events (
    event_id text NOT NULL,
    consumer text NOT NULL,
    processed_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);



--
-- Name: search_log; Type: TABLE; Schema: search; Owner: root
--

CREATE TABLE search.search_log (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id uuid,
    session_id character varying(64),
    query character varying(200) NOT NULL,
    filters_hash character varying(64),
    result_count integer NOT NULL,
    clicked_product_id uuid,
    source character varying(20),
    created_at timestamp(6) without time zone DEFAULT now() NOT NULL
)
PARTITION BY RANGE (created_at);



--
-- Name: search_log_2026_05; Type: TABLE; Schema: search; Owner: root
--

CREATE TABLE search.search_log_2026_05 (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id uuid,
    session_id character varying(64),
    query character varying(200) NOT NULL,
    filters_hash character varying(64),
    result_count integer NOT NULL,
    clicked_product_id uuid,
    source character varying(20),
    created_at timestamp(6) without time zone DEFAULT now() NOT NULL
);



--
-- Name: search_log_2026_06; Type: TABLE; Schema: search; Owner: root
--

CREATE TABLE search.search_log_2026_06 (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id uuid,
    session_id character varying(64),
    query character varying(200) NOT NULL,
    filters_hash character varying(64),
    result_count integer NOT NULL,
    clicked_product_id uuid,
    source character varying(20),
    created_at timestamp(6) without time zone DEFAULT now() NOT NULL
);



--
-- Name: cart_items; Type: TABLE; Schema: trading; Owner: root
--

CREATE TABLE trading.cart_items (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    cart_id uuid NOT NULL,
    shop_id uuid NOT NULL,
    shop_name text,
    sku_id uuid NOT NULL,
    sku_info jsonb,
    product_img text,
    price numeric(19,4) NOT NULL,
    quantity integer NOT NULL,
    is_selected boolean DEFAULT true NOT NULL,
    version integer DEFAULT 0 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL
);



--
-- Name: carts; Type: TABLE; Schema: trading; Owner: root
--

CREATE TABLE trading.carts (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    user_id uuid,
    session_id text,
    status trading."CartStatus" DEFAULT 'ACTIVE'::trading."CartStatus" NOT NULL,
    expires_at timestamp(3) without time zone,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL
);



--
-- Name: order_items; Type: TABLE; Schema: trading; Owner: root
--

CREATE TABLE trading.order_items (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    order_id uuid NOT NULL,
    sku_id uuid NOT NULL,
    sku_info jsonb,
    product_img text,
    price numeric(19,4) NOT NULL,
    quantity integer NOT NULL
);



--
-- Name: order_status_histories; Type: TABLE; Schema: trading; Owner: root
--

CREATE TABLE trading.order_status_histories (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    order_id uuid NOT NULL,
    from_status trading."OrderStatus" NOT NULL,
    to_status trading."OrderStatus" NOT NULL,
    reason text,
    changed_by text NOT NULL,
    metadata jsonb,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);



--
-- Name: orders; Type: TABLE; Schema: trading; Owner: root
--

CREATE TABLE trading.orders (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    order_number text NOT NULL,
    group_id uuid,
    user_id uuid,
    shop_id uuid NOT NULL,
    shop_name text NOT NULL,
    sub_total numeric(19,4) NOT NULL,
    shipping_fee numeric(19,4) DEFAULT 0 NOT NULL,
    discount numeric(19,4) DEFAULT 0 NOT NULL,
    total_price numeric(19,4) NOT NULL,
    currency_code text DEFAULT 'VND'::text NOT NULL,
    shipping_address jsonb NOT NULL,
    status trading."OrderStatus" DEFAULT 'PENDING'::trading."OrderStatus" NOT NULL,
    applied_coupon text,
    idempotency_key text,
    version integer DEFAULT 0 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL,
    delivered_at timestamp(3) without time zone
);



--
-- Name: payment_transactions; Type: TABLE; Schema: trading; Owner: root
--

CREATE TABLE trading.payment_transactions (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    payment_id uuid NOT NULL,
    type trading."PaymentTransactionType" NOT NULL,
    status trading."PaymentTransactionStatus" NOT NULL,
    amount numeric(19,4) NOT NULL,
    provider_ref text,
    provider_code text,
    error_message text,
    raw_request jsonb,
    raw_response jsonb,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT chk_pt_amount_positive CHECK ((amount > (0)::numeric))
);



--
-- Name: payments; Type: TABLE; Schema: trading; Owner: root
--

CREATE TABLE trading.payments (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    group_id uuid NOT NULL,
    user_id uuid,
    amount numeric(19,4) NOT NULL,
    refunded_amount numeric(19,4) DEFAULT 0 NOT NULL,
    currency_code text DEFAULT 'VND'::text NOT NULL,
    provider trading."PaymentProvider" NOT NULL,
    provider_txn_id text,
    status trading."PaymentStatus" DEFAULT 'PENDING'::trading."PaymentStatus" NOT NULL,
    paid_at timestamp(3) without time zone,
    expired_at timestamp(3) without time zone NOT NULL,
    failed_at timestamp(3) without time zone,
    refunded_at timestamp(3) without time zone,
    metadata jsonb,
    failure_code text,
    version integer DEFAULT 0 NOT NULL,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp(3) without time zone NOT NULL,
    CONSTRAINT chk_payment_amount_positive CHECK ((amount > (0)::numeric)),
    CONSTRAINT chk_payment_refunded_amount_nonneg CHECK ((refunded_amount >= (0)::numeric)),
    CONSTRAINT chk_payment_refunded_lte_amount CHECK ((refunded_amount <= amount))
);



--
-- Name: CONSTRAINT chk_payment_refunded_lte_amount ON payments; Type: COMMENT; Schema: trading; Owner: root
--

COMMENT ON CONSTRAINT chk_payment_refunded_lte_amount ON trading.payments IS 'Phase 8: refundedAmount = 0 hoặc = amount (full refund only). Phase 12 sẽ cho partial.';


--
-- Name: refund_requests; Type: TABLE; Schema: trading; Owner: root
--

CREATE TABLE trading.refund_requests (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    order_id uuid NOT NULL,
    user_id uuid NOT NULL,
    reason_code trading."RefundReasonCode" NOT NULL,
    reason_text text NOT NULL,
    evidence_urls text[] DEFAULT ARRAY[]::text[],
    status trading."RefundRequestStatus" DEFAULT 'PENDING'::trading."RefundRequestStatus" NOT NULL,
    admin_note text,
    admin_user_id uuid,
    payment_id uuid,
    refunded_amount numeric(19,4),
    provider_refund_id text,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    processed_at timestamp(3) without time zone
);



--
-- Name: saga_states; Type: TABLE; Schema: trading; Owner: root
--

CREATE TABLE trading.saga_states (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    saga_type text NOT NULL,
    aggregate_id uuid NOT NULL,
    current_step text NOT NULL,
    payload jsonb NOT NULL,
    status trading."SagaStatus" DEFAULT 'RUNNING'::trading."SagaStatus" NOT NULL,
    completed_steps text[],
    compensations_run text[],
    last_error text,
    started_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    completed_at timestamp(3) without time zone,
    updated_at timestamp(3) without time zone NOT NULL
);



--
-- Name: search_log_2026_05; Type: TABLE ATTACH; Schema: search; Owner: root
--

ALTER TABLE ONLY search.search_log ATTACH PARTITION search.search_log_2026_05 FOR VALUES FROM ('2026-05-01 00:00:00') TO ('2026-06-01 00:00:00');


--
-- Name: search_log_2026_06; Type: TABLE ATTACH; Schema: search; Owner: root
--

ALTER TABLE ONLY search.search_log ATTACH PARTITION search.search_log_2026_06 FOR VALUES FROM ('2026-06-01 00:00:00') TO ('2026-07-01 00:00:00');


--
-- Name: inventory_ledger id; Type: DEFAULT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.inventory_ledger ALTER COLUMN id SET DEFAULT nextval('catalog.inventory_ledger_id_seq'::regclass);


--
-- Name: permissions id; Type: DEFAULT; Schema: iam; Owner: root
--

ALTER TABLE ONLY iam.permissions ALTER COLUMN id SET DEFAULT nextval('iam.permissions_id_seq'::regclass);


--
-- Name: role_permissions id; Type: DEFAULT; Schema: iam; Owner: root
--

ALTER TABLE ONLY iam.role_permissions ALTER COLUMN id SET DEFAULT nextval('iam.role_permissions_id_seq'::regclass);


--
-- Name: outbox_events id; Type: DEFAULT; Schema: platform; Owner: root
--

ALTER TABLE ONLY platform.outbox_events ALTER COLUMN id SET DEFAULT nextval('platform.outbox_events_id_seq'::regclass);


--
-- Name: attribute_values attribute_values_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.attribute_values
    ADD CONSTRAINT attribute_values_pkey PRIMARY KEY (id);


--
-- Name: categories categories_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.categories
    ADD CONSTRAINT categories_pkey PRIMARY KEY (id);


--
-- Name: category_closures category_closures_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.category_closures
    ADD CONSTRAINT category_closures_pkey PRIMARY KEY (ancestor_id, descendant_id);


--
-- Name: inventories inventories_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.inventories
    ADD CONSTRAINT inventories_pkey PRIMARY KEY (id);


--
-- Name: inventory_ledger inventory_ledger_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.inventory_ledger
    ADD CONSTRAINT inventory_ledger_pkey PRIMARY KEY (id);


--
-- Name: product_attributes product_attributes_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.product_attributes
    ADD CONSTRAINT product_attributes_pkey PRIMARY KEY (id);


--
-- Name: product_images product_images_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.product_images
    ADD CONSTRAINT product_images_pkey PRIMARY KEY (id);


--
-- Name: product_reviews product_reviews_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.product_reviews
    ADD CONSTRAINT product_reviews_pkey PRIMARY KEY (id);


--
-- Name: product_skus product_skus_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.product_skus
    ADD CONSTRAINT product_skus_pkey PRIMARY KEY (id);


--
-- Name: product_view product_view_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.product_view
    ADD CONSTRAINT product_view_pkey PRIMARY KEY (id);


--
-- Name: products products_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.products
    ADD CONSTRAINT products_pkey PRIMARY KEY (id);


--
-- Name: review_reports review_reports_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.review_reports
    ADD CONSTRAINT review_reports_pkey PRIMARY KEY (id);


--
-- Name: review_votes review_votes_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.review_votes
    ADD CONSTRAINT review_votes_pkey PRIMARY KEY (id);


--
-- Name: shops shops_pkey; Type: CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.shops
    ADD CONSTRAINT shops_pkey PRIMARY KEY (id);


--
-- Name: permissions permissions_pkey; Type: CONSTRAINT; Schema: iam; Owner: root
--

ALTER TABLE ONLY iam.permissions
    ADD CONSTRAINT permissions_pkey PRIMARY KEY (id);


--
-- Name: role_permissions role_permissions_pkey; Type: CONSTRAINT; Schema: iam; Owner: root
--

ALTER TABLE ONLY iam.role_permissions
    ADD CONSTRAINT role_permissions_pkey PRIMARY KEY (id);


--
-- Name: seller_applications seller_applications_pkey; Type: CONSTRAINT; Schema: iam; Owner: root
--

ALTER TABLE ONLY iam.seller_applications
    ADD CONSTRAINT seller_applications_pkey PRIMARY KEY (id);


--
-- Name: users users_pkey; Type: CONSTRAINT; Schema: iam; Owner: root
--

ALTER TABLE ONLY iam.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);


--
-- Name: campaigns campaigns_pkey; Type: CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.campaigns
    ADD CONSTRAINT campaigns_pkey PRIMARY KEY (id);


--
-- Name: coupons coupons_pkey; Type: CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.coupons
    ADD CONSTRAINT coupons_pkey PRIMARY KEY (id);


--
-- Name: flash_sale_campaigns flash_sale_campaigns_pkey; Type: CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.flash_sale_campaigns
    ADD CONSTRAINT flash_sale_campaigns_pkey PRIMARY KEY (id);


--
-- Name: flash_sale_items flash_sale_items_pkey; Type: CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.flash_sale_items
    ADD CONSTRAINT flash_sale_items_pkey PRIMARY KEY (id);


--
-- Name: payment_discounts payment_discounts_pkey; Type: CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.payment_discounts
    ADD CONSTRAINT payment_discounts_pkey PRIMARY KEY (id);


--
-- Name: voucher_wallets voucher_wallets_pkey; Type: CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.voucher_wallets
    ADD CONSTRAINT voucher_wallets_pkey PRIMARY KEY (id);


--
-- Name: audit_logs audit_logs_pkey; Type: CONSTRAINT; Schema: platform; Owner: root
--

ALTER TABLE ONLY platform.audit_logs
    ADD CONSTRAINT audit_logs_pkey PRIMARY KEY (id);


--
-- Name: email_delivery_logs email_delivery_logs_pkey; Type: CONSTRAINT; Schema: platform; Owner: root
--

ALTER TABLE ONLY platform.email_delivery_logs
    ADD CONSTRAINT email_delivery_logs_pkey PRIMARY KEY (id);


--
-- Name: feature_flags feature_flags_pkey; Type: CONSTRAINT; Schema: platform; Owner: root
--

ALTER TABLE ONLY platform.feature_flags
    ADD CONSTRAINT feature_flags_pkey PRIMARY KEY (id);


--
-- Name: file_objects file_objects_pkey; Type: CONSTRAINT; Schema: platform; Owner: root
--

ALTER TABLE ONLY platform.file_objects
    ADD CONSTRAINT file_objects_pkey PRIMARY KEY (id);


--
-- Name: file_references file_references_pkey; Type: CONSTRAINT; Schema: platform; Owner: root
--

ALTER TABLE ONLY platform.file_references
    ADD CONSTRAINT file_references_pkey PRIMARY KEY (id);


--
-- Name: idempotency_keys idempotency_keys_pkey; Type: CONSTRAINT; Schema: platform; Owner: root
--

ALTER TABLE ONLY platform.idempotency_keys
    ADD CONSTRAINT idempotency_keys_pkey PRIMARY KEY (user_id, endpoint, key);


--
-- Name: notification_preferences notification_preferences_pkey; Type: CONSTRAINT; Schema: platform; Owner: root
--

ALTER TABLE ONLY platform.notification_preferences
    ADD CONSTRAINT notification_preferences_pkey PRIMARY KEY (user_id, type, channel);


--
-- Name: notifications notifications_pkey; Type: CONSTRAINT; Schema: platform; Owner: root
--

ALTER TABLE ONLY platform.notifications
    ADD CONSTRAINT notifications_pkey PRIMARY KEY (id);


--
-- Name: outbox_events outbox_events_pkey; Type: CONSTRAINT; Schema: platform; Owner: root
--

ALTER TABLE ONLY platform.outbox_events
    ADD CONSTRAINT outbox_events_pkey PRIMARY KEY (id);


--
-- Name: processed_events processed_events_pkey; Type: CONSTRAINT; Schema: platform; Owner: root
--

ALTER TABLE ONLY platform.processed_events
    ADD CONSTRAINT processed_events_pkey PRIMARY KEY (event_id, consumer);


--
-- Name: search_log search_log_pkey; Type: CONSTRAINT; Schema: search; Owner: root
--

ALTER TABLE ONLY search.search_log
    ADD CONSTRAINT search_log_pkey PRIMARY KEY (id, created_at);


--
-- Name: search_log_2026_05 search_log_2026_05_pkey; Type: CONSTRAINT; Schema: search; Owner: root
--

ALTER TABLE ONLY search.search_log_2026_05
    ADD CONSTRAINT search_log_2026_05_pkey PRIMARY KEY (id, created_at);


--
-- Name: search_log_2026_06 search_log_2026_06_pkey; Type: CONSTRAINT; Schema: search; Owner: root
--

ALTER TABLE ONLY search.search_log_2026_06
    ADD CONSTRAINT search_log_2026_06_pkey PRIMARY KEY (id, created_at);


--
-- Name: cart_items cart_items_pkey; Type: CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.cart_items
    ADD CONSTRAINT cart_items_pkey PRIMARY KEY (id);


--
-- Name: carts carts_pkey; Type: CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.carts
    ADD CONSTRAINT carts_pkey PRIMARY KEY (id);


--
-- Name: order_items order_items_pkey; Type: CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.order_items
    ADD CONSTRAINT order_items_pkey PRIMARY KEY (id);


--
-- Name: order_status_histories order_status_histories_pkey; Type: CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.order_status_histories
    ADD CONSTRAINT order_status_histories_pkey PRIMARY KEY (id);


--
-- Name: orders orders_pkey; Type: CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.orders
    ADD CONSTRAINT orders_pkey PRIMARY KEY (id);


--
-- Name: payment_transactions payment_transactions_pkey; Type: CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.payment_transactions
    ADD CONSTRAINT payment_transactions_pkey PRIMARY KEY (id);


--
-- Name: payments payments_pkey; Type: CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.payments
    ADD CONSTRAINT payments_pkey PRIMARY KEY (id);


--
-- Name: refund_requests refund_requests_pkey; Type: CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.refund_requests
    ADD CONSTRAINT refund_requests_pkey PRIMARY KEY (id);


--
-- Name: saga_states saga_states_pkey; Type: CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.saga_states
    ADD CONSTRAINT saga_states_pkey PRIMARY KEY (id);


--
-- Name: attribute_values_attribute_id_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX attribute_values_attribute_id_idx ON catalog.attribute_values USING btree (attribute_id);


--
-- Name: categories_parent_id_position_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX categories_parent_id_position_idx ON catalog.categories USING btree (parent_id, "position");


--
-- Name: categories_slug_key; Type: INDEX; Schema: catalog; Owner: root
--

CREATE UNIQUE INDEX categories_slug_key ON catalog.categories USING btree (slug);


--
-- Name: category_closures_descendant_id_depth_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX category_closures_descendant_id_depth_idx ON catalog.category_closures USING btree (descendant_id, depth);


--
-- Name: idx_pv_category; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX idx_pv_category ON catalog.product_view USING btree (category_id, status, deleted, created_at DESC);


--
-- Name: idx_pv_category_path; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX idx_pv_category_path ON catalog.product_view USING gin (category_path);


--
-- Name: idx_pv_flash; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX idx_pv_flash ON catalog.product_view USING btree (status, deleted, created_at DESC) WHERE (is_flash_sale = true);


--
-- Name: idx_pv_listing; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX idx_pv_listing ON catalog.product_view USING btree (status, deleted, created_at DESC, id DESC);


--
-- Name: idx_pv_popular; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX idx_pv_popular ON catalog.product_view USING btree (status, deleted, avg_rating DESC, review_count DESC);


--
-- Name: idx_pv_price; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX idx_pv_price ON catalog.product_view USING btree (status, deleted, min_price);


--
-- Name: idx_pv_search_vector; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX idx_pv_search_vector ON catalog.product_view USING gin (search_vector);


--
-- Name: idx_pv_shop; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX idx_pv_shop ON catalog.product_view USING btree (shop_id, status, deleted, created_at DESC);


--
-- Name: idx_pv_sku_attributes; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX idx_pv_sku_attributes ON catalog.product_view USING gin (sku_attributes);


--
-- Name: idx_pv_sold_count; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX idx_pv_sold_count ON catalog.product_view USING btree (sold_count DESC) WHERE ((status = 1) AND (deleted = 0));


--
-- Name: inventories_sku_id_key; Type: INDEX; Schema: catalog; Owner: root
--

CREATE UNIQUE INDEX inventories_sku_id_key ON catalog.inventories USING btree (sku_id);


--
-- Name: inventory_ledger_idempotency_key_key; Type: INDEX; Schema: catalog; Owner: root
--

CREATE UNIQUE INDEX inventory_ledger_idempotency_key_key ON catalog.inventory_ledger USING btree (idempotency_key);


--
-- Name: inventory_ledger_order_id_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX inventory_ledger_order_id_idx ON catalog.inventory_ledger USING btree (order_id);


--
-- Name: inventory_ledger_sku_id_created_at_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX inventory_ledger_sku_id_created_at_idx ON catalog.inventory_ledger USING btree (sku_id, created_at);


--
-- Name: product_attributes_product_id_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX product_attributes_product_id_idx ON catalog.product_attributes USING btree (product_id);


--
-- Name: product_images_product_id_position_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX product_images_product_id_position_idx ON catalog.product_images USING btree (product_id, "position");


--
-- Name: product_reviews_order_item_id_key; Type: INDEX; Schema: catalog; Owner: root
--

CREATE UNIQUE INDEX product_reviews_order_item_id_key ON catalog.product_reviews USING btree (order_item_id);


--
-- Name: product_reviews_product_id_status_created_at_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX product_reviews_product_id_status_created_at_idx ON catalog.product_reviews USING btree (product_id, status, created_at DESC);


--
-- Name: product_reviews_shop_id_status_created_at_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX product_reviews_shop_id_status_created_at_idx ON catalog.product_reviews USING btree (shop_id, status, created_at DESC);


--
-- Name: product_reviews_status_created_at_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX product_reviews_status_created_at_idx ON catalog.product_reviews USING btree (status, created_at DESC);


--
-- Name: product_reviews_user_id_created_at_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX product_reviews_user_id_created_at_idx ON catalog.product_reviews USING btree (user_id, created_at DESC);


--
-- Name: product_skus_product_id_status_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX product_skus_product_id_status_idx ON catalog.product_skus USING btree (product_id, status);


--
-- Name: product_skus_sku_key; Type: INDEX; Schema: catalog; Owner: root
--

CREATE UNIQUE INDEX product_skus_sku_key ON catalog.product_skus USING btree (sku);


--
-- Name: product_view_slug_key; Type: INDEX; Schema: catalog; Owner: root
--

CREATE UNIQUE INDEX product_view_slug_key ON catalog.product_view USING btree (slug);


--
-- Name: products_category_id_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX products_category_id_idx ON catalog.products USING btree (category_id);


--
-- Name: products_shop_id_idx; Type: INDEX; Schema: catalog; Owner: root
--

CREATE INDEX products_shop_id_idx ON catalog.products USING btree (shop_id);


--
-- Name: products_slug_key; Type: INDEX; Schema: catalog; Owner: root
--

CREATE UNIQUE INDEX products_slug_key ON catalog.products USING btree (slug);


--
-- Name: shops_owner_id_key; Type: INDEX; Schema: catalog; Owner: root
--

CREATE UNIQUE INDEX shops_owner_id_key ON catalog.shops USING btree (owner_id);


--
-- Name: uniq_review_report; Type: INDEX; Schema: catalog; Owner: root
--

CREATE UNIQUE INDEX uniq_review_report ON catalog.review_reports USING btree (review_id, reporter_id);


--
-- Name: uniq_review_vote; Type: INDEX; Schema: catalog; Owner: root
--

CREATE UNIQUE INDEX uniq_review_vote ON catalog.review_votes USING btree (review_id, user_id);


--
-- Name: ux_product_images_main; Type: INDEX; Schema: catalog; Owner: root
--

CREATE UNIQUE INDEX ux_product_images_main ON catalog.product_images USING btree (product_id) WHERE (is_main = true);


--
-- Name: permissions_key_key; Type: INDEX; Schema: iam; Owner: root
--

CREATE UNIQUE INDEX permissions_key_key ON iam.permissions USING btree (key);


--
-- Name: role_permissions_permission_id_idx; Type: INDEX; Schema: iam; Owner: root
--

CREATE INDEX role_permissions_permission_id_idx ON iam.role_permissions USING btree (permission_id);


--
-- Name: role_permissions_role_permission_id_key; Type: INDEX; Schema: iam; Owner: root
--

CREATE UNIQUE INDEX role_permissions_role_permission_id_key ON iam.role_permissions USING btree (role, permission_id);


--
-- Name: seller_applications_user_id_key; Type: INDEX; Schema: iam; Owner: root
--

CREATE UNIQUE INDEX seller_applications_user_id_key ON iam.seller_applications USING btree (user_id);


--
-- Name: users_email_key; Type: INDEX; Schema: iam; Owner: root
--

CREATE UNIQUE INDEX users_email_key ON iam.users USING btree (email);


--
-- Name: coupons_campaign_id_idx; Type: INDEX; Schema: marketing; Owner: root
--

CREATE INDEX coupons_campaign_id_idx ON marketing.coupons USING btree (campaign_id);


--
-- Name: coupons_code_key; Type: INDEX; Schema: marketing; Owner: root
--

CREATE UNIQUE INDEX coupons_code_key ON marketing.coupons USING btree (code);


--
-- Name: flash_sale_campaigns_slug_key; Type: INDEX; Schema: marketing; Owner: root
--

CREATE UNIQUE INDEX flash_sale_campaigns_slug_key ON marketing.flash_sale_campaigns USING btree (slug);


--
-- Name: flash_sale_campaigns_start_time_end_time_idx; Type: INDEX; Schema: marketing; Owner: root
--

CREATE INDEX flash_sale_campaigns_start_time_end_time_idx ON marketing.flash_sale_campaigns USING btree (start_time, end_time);


--
-- Name: flash_sale_campaigns_status_start_time_idx; Type: INDEX; Schema: marketing; Owner: root
--

CREATE INDEX flash_sale_campaigns_status_start_time_idx ON marketing.flash_sale_campaigns USING btree (status, start_time);


--
-- Name: flash_sale_items_campaign_id_idx; Type: INDEX; Schema: marketing; Owner: root
--

CREATE INDEX flash_sale_items_campaign_id_idx ON marketing.flash_sale_items USING btree (campaign_id);


--
-- Name: flash_sale_items_campaign_id_sku_id_key; Type: INDEX; Schema: marketing; Owner: root
--

CREATE UNIQUE INDEX flash_sale_items_campaign_id_sku_id_key ON marketing.flash_sale_items USING btree (campaign_id, sku_id);


--
-- Name: flash_sale_items_sku_id_idx; Type: INDEX; Schema: marketing; Owner: root
--

CREATE INDEX flash_sale_items_sku_id_idx ON marketing.flash_sale_items USING btree (sku_id);


--
-- Name: idx_coupons_platform_kind; Type: INDEX; Schema: marketing; Owner: root
--

CREATE INDEX idx_coupons_platform_kind ON marketing.coupons USING btree (kind, campaign_id) WHERE (shop_id IS NULL);


--
-- Name: idx_coupons_shop_kind; Type: INDEX; Schema: marketing; Owner: root
--

CREATE INDEX idx_coupons_shop_kind ON marketing.coupons USING btree (shop_id, kind) WHERE (shop_id IS NOT NULL);


--
-- Name: payment_discounts_coupon_id_idx; Type: INDEX; Schema: marketing; Owner: root
--

CREATE INDEX payment_discounts_coupon_id_idx ON marketing.payment_discounts USING btree (coupon_id);


--
-- Name: payment_discounts_group_id_idx; Type: INDEX; Schema: marketing; Owner: root
--

CREATE INDEX payment_discounts_group_id_idx ON marketing.payment_discounts USING btree (group_id);


--
-- Name: voucher_wallets_user_id_coupon_id_key; Type: INDEX; Schema: marketing; Owner: root
--

CREATE UNIQUE INDEX voucher_wallets_user_id_coupon_id_key ON marketing.voucher_wallets USING btree (user_id, coupon_id);


--
-- Name: voucher_wallets_user_id_used_at_expires_at_idx; Type: INDEX; Schema: marketing; Owner: root
--

CREATE INDEX voucher_wallets_user_id_used_at_expires_at_idx ON marketing.voucher_wallets USING btree (user_id, used_at, expires_at);


--
-- Name: audit_logs_entity_type_entity_id_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX audit_logs_entity_type_entity_id_idx ON platform.audit_logs USING btree (entity_type, entity_id);


--
-- Name: audit_logs_user_id_created_at_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX audit_logs_user_id_created_at_idx ON platform.audit_logs USING btree (user_id, created_at);


--
-- Name: email_log_notif_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX email_log_notif_idx ON platform.email_delivery_logs USING btree (notification_id);


--
-- Name: email_log_status_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX email_log_status_idx ON platform.email_delivery_logs USING btree (status, created_at DESC);


--
-- Name: feature_flags_enabled_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX feature_flags_enabled_idx ON platform.feature_flags USING btree (enabled);


--
-- Name: feature_flags_name_key; Type: INDEX; Schema: platform; Owner: root
--

CREATE UNIQUE INDEX feature_flags_name_key ON platform.feature_flags USING btree (name);


--
-- Name: file_objects_checksum_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX file_objects_checksum_idx ON platform.file_objects USING btree (checksum);


--
-- Name: file_objects_checksum_key; Type: INDEX; Schema: platform; Owner: root
--

CREATE UNIQUE INDEX file_objects_checksum_key ON platform.file_objects USING btree (checksum);


--
-- Name: file_objects_object_key_key; Type: INDEX; Schema: platform; Owner: root
--

CREATE UNIQUE INDEX file_objects_object_key_key ON platform.file_objects USING btree (object_key);


--
-- Name: file_objects_status_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX file_objects_status_idx ON platform.file_objects USING btree (status);


--
-- Name: file_references_deleted_created_at_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX file_references_deleted_created_at_idx ON platform.file_references USING btree (deleted, created_at);


--
-- Name: file_references_entity_type_entity_id_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX file_references_entity_type_entity_id_idx ON platform.file_references USING btree (entity_type, entity_id);


--
-- Name: file_references_file_id_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX file_references_file_id_idx ON platform.file_references USING btree (file_id);


--
-- Name: file_references_uploaded_by_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX file_references_uploaded_by_idx ON platform.file_references USING btree (uploaded_by);


--
-- Name: idempotency_keys_expires_at_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX idempotency_keys_expires_at_idx ON platform.idempotency_keys USING btree (expires_at);


--
-- Name: idempotency_keys_status_locked_at_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX idempotency_keys_status_locked_at_idx ON platform.idempotency_keys USING btree (status, locked_at);


--
-- Name: notif_user_created_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX notif_user_created_idx ON platform.notifications USING btree (user_id, created_at DESC);


--
-- Name: notif_user_unread_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX notif_user_unread_idx ON platform.notifications USING btree (user_id, is_read, created_at DESC);


--
-- Name: notifications_event_id_user_id_key; Type: INDEX; Schema: platform; Owner: root
--

CREATE UNIQUE INDEX notifications_event_id_user_id_key ON platform.notifications USING btree (event_id, user_id);


--
-- Name: outbox_events_aggregate_type_aggregate_id_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX outbox_events_aggregate_type_aggregate_id_idx ON platform.outbox_events USING btree (aggregate_type, aggregate_id);


--
-- Name: outbox_events_status_next_retry_at_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX outbox_events_status_next_retry_at_idx ON platform.outbox_events USING btree (status, next_retry_at);


--
-- Name: outbox_pending_idx; Type: INDEX; Schema: platform; Owner: root
--

CREATE INDEX outbox_pending_idx ON platform.outbox_events USING btree (created_at) WHERE (status = 'PENDING'::platform."OutboxStatus");


--
-- Name: idx_search_log_zero; Type: INDEX; Schema: search; Owner: root
--

CREATE INDEX idx_search_log_zero ON ONLY search.search_log USING btree (created_at) WHERE (result_count = 0);


--
-- Name: search_log_2026_05_created_at_idx; Type: INDEX; Schema: search; Owner: root
--

CREATE INDEX search_log_2026_05_created_at_idx ON search.search_log_2026_05 USING btree (created_at) WHERE (result_count = 0);


--
-- Name: search_log_query_created_at_idx; Type: INDEX; Schema: search; Owner: root
--

CREATE INDEX search_log_query_created_at_idx ON ONLY search.search_log USING btree (query, created_at);


--
-- Name: search_log_2026_05_query_created_at_idx; Type: INDEX; Schema: search; Owner: root
--

CREATE INDEX search_log_2026_05_query_created_at_idx ON search.search_log_2026_05 USING btree (query, created_at);


--
-- Name: search_log_2026_06_created_at_idx; Type: INDEX; Schema: search; Owner: root
--

CREATE INDEX search_log_2026_06_created_at_idx ON search.search_log_2026_06 USING btree (created_at) WHERE (result_count = 0);


--
-- Name: search_log_2026_06_query_created_at_idx; Type: INDEX; Schema: search; Owner: root
--

CREATE INDEX search_log_2026_06_query_created_at_idx ON search.search_log_2026_06 USING btree (query, created_at);


--
-- Name: cart_items_cart_id_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX cart_items_cart_id_idx ON trading.cart_items USING btree (cart_id);


--
-- Name: cart_items_cart_id_sku_id_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX cart_items_cart_id_sku_id_idx ON trading.cart_items USING btree (cart_id, sku_id);


--
-- Name: cart_items_shop_id_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX cart_items_shop_id_idx ON trading.cart_items USING btree (shop_id);


--
-- Name: carts_session_id_status_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX carts_session_id_status_idx ON trading.carts USING btree (session_id, status);


--
-- Name: carts_status_expires_at_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX carts_status_expires_at_idx ON trading.carts USING btree (status, expires_at);


--
-- Name: carts_user_id_status_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX carts_user_id_status_idx ON trading.carts USING btree (user_id, status);


--
-- Name: order_items_order_id_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX order_items_order_id_idx ON trading.order_items USING btree (order_id);


--
-- Name: order_status_histories_order_id_created_at_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX order_status_histories_order_id_created_at_idx ON trading.order_status_histories USING btree (order_id, created_at);


--
-- Name: orders_group_id_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX orders_group_id_idx ON trading.orders USING btree (group_id);


--
-- Name: orders_idempotency_key_key; Type: INDEX; Schema: trading; Owner: root
--

CREATE UNIQUE INDEX orders_idempotency_key_key ON trading.orders USING btree (idempotency_key);


--
-- Name: orders_order_number_key; Type: INDEX; Schema: trading; Owner: root
--

CREATE UNIQUE INDEX orders_order_number_key ON trading.orders USING btree (order_number);


--
-- Name: orders_shop_id_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX orders_shop_id_idx ON trading.orders USING btree (shop_id);


--
-- Name: orders_user_id_created_at_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX orders_user_id_created_at_idx ON trading.orders USING btree (user_id, created_at);


--
-- Name: payment_transactions_payment_id_created_at_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX payment_transactions_payment_id_created_at_idx ON trading.payment_transactions USING btree (payment_id, created_at DESC);


--
-- Name: payment_transactions_provider_ref_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX payment_transactions_provider_ref_idx ON trading.payment_transactions USING btree (provider_ref);


--
-- Name: payments_group_id_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX payments_group_id_idx ON trading.payments USING btree (group_id);


--
-- Name: payments_provider_txn_id_key; Type: INDEX; Schema: trading; Owner: root
--

CREATE UNIQUE INDEX payments_provider_txn_id_key ON trading.payments USING btree (provider_txn_id);


--
-- Name: payments_status_expired_at_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX payments_status_expired_at_idx ON trading.payments USING btree (status, expired_at);


--
-- Name: payments_user_id_created_at_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX payments_user_id_created_at_idx ON trading.payments USING btree (user_id, created_at DESC);


--
-- Name: refund_requests_status_created_at_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX refund_requests_status_created_at_idx ON trading.refund_requests USING btree (status, created_at DESC);


--
-- Name: refund_requests_user_id_created_at_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX refund_requests_user_id_created_at_idx ON trading.refund_requests USING btree (user_id, created_at DESC);


--
-- Name: saga_states_aggregate_id_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX saga_states_aggregate_id_idx ON trading.saga_states USING btree (aggregate_id);


--
-- Name: saga_states_status_updated_at_idx; Type: INDEX; Schema: trading; Owner: root
--

CREATE INDEX saga_states_status_updated_at_idx ON trading.saga_states USING btree (status, updated_at);


--
-- Name: uniq_refund_request_active; Type: INDEX; Schema: trading; Owner: root
--

CREATE UNIQUE INDEX uniq_refund_request_active ON trading.refund_requests USING btree (order_id, status);


--
-- Name: uq_one_pending_payment_per_group; Type: INDEX; Schema: trading; Owner: root
--

CREATE UNIQUE INDEX uq_one_pending_payment_per_group ON trading.payments USING btree (group_id) WHERE (status = 'PENDING'::trading."PaymentStatus");


--
-- Name: INDEX uq_one_pending_payment_per_group; Type: COMMENT; Schema: trading; Owner: root
--

COMMENT ON INDEX trading.uq_one_pending_payment_per_group IS 'Max 1 PENDING per groupId. FAILED/EXPIRED có thể coexist (user retry).';


--
-- Name: search_log_2026_05_created_at_idx; Type: INDEX ATTACH; Schema: search; Owner: root
--

ALTER INDEX search.idx_search_log_zero ATTACH PARTITION search.search_log_2026_05_created_at_idx;


--
-- Name: search_log_2026_05_pkey; Type: INDEX ATTACH; Schema: search; Owner: root
--

ALTER INDEX search.search_log_pkey ATTACH PARTITION search.search_log_2026_05_pkey;


--
-- Name: search_log_2026_05_query_created_at_idx; Type: INDEX ATTACH; Schema: search; Owner: root
--

ALTER INDEX search.search_log_query_created_at_idx ATTACH PARTITION search.search_log_2026_05_query_created_at_idx;


--
-- Name: search_log_2026_06_created_at_idx; Type: INDEX ATTACH; Schema: search; Owner: root
--

ALTER INDEX search.idx_search_log_zero ATTACH PARTITION search.search_log_2026_06_created_at_idx;


--
-- Name: search_log_2026_06_pkey; Type: INDEX ATTACH; Schema: search; Owner: root
--

ALTER INDEX search.search_log_pkey ATTACH PARTITION search.search_log_2026_06_pkey;


--
-- Name: search_log_2026_06_query_created_at_idx; Type: INDEX ATTACH; Schema: search; Owner: root
--

ALTER INDEX search.search_log_query_created_at_idx ATTACH PARTITION search.search_log_2026_06_query_created_at_idx;


--
-- Name: attribute_values attribute_values_attribute_id_fkey; Type: FK CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.attribute_values
    ADD CONSTRAINT attribute_values_attribute_id_fkey FOREIGN KEY (attribute_id) REFERENCES catalog.product_attributes(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: categories categories_parent_id_fkey; Type: FK CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.categories
    ADD CONSTRAINT categories_parent_id_fkey FOREIGN KEY (parent_id) REFERENCES catalog.categories(id) ON UPDATE CASCADE ON DELETE RESTRICT;


--
-- Name: category_closures category_closures_ancestor_id_fkey; Type: FK CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.category_closures
    ADD CONSTRAINT category_closures_ancestor_id_fkey FOREIGN KEY (ancestor_id) REFERENCES catalog.categories(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: category_closures category_closures_descendant_id_fkey; Type: FK CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.category_closures
    ADD CONSTRAINT category_closures_descendant_id_fkey FOREIGN KEY (descendant_id) REFERENCES catalog.categories(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: inventories inventories_sku_id_fkey; Type: FK CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.inventories
    ADD CONSTRAINT inventories_sku_id_fkey FOREIGN KEY (sku_id) REFERENCES catalog.product_skus(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: product_attributes product_attributes_product_id_fkey; Type: FK CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.product_attributes
    ADD CONSTRAINT product_attributes_product_id_fkey FOREIGN KEY (product_id) REFERENCES catalog.products(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: product_images product_images_product_id_fkey; Type: FK CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.product_images
    ADD CONSTRAINT product_images_product_id_fkey FOREIGN KEY (product_id) REFERENCES catalog.products(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: product_reviews product_reviews_product_id_fkey; Type: FK CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.product_reviews
    ADD CONSTRAINT product_reviews_product_id_fkey FOREIGN KEY (product_id) REFERENCES catalog.products(id) ON UPDATE CASCADE ON DELETE RESTRICT;


--
-- Name: product_skus product_skus_product_id_fkey; Type: FK CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.product_skus
    ADD CONSTRAINT product_skus_product_id_fkey FOREIGN KEY (product_id) REFERENCES catalog.products(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: products products_category_id_fkey; Type: FK CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.products
    ADD CONSTRAINT products_category_id_fkey FOREIGN KEY (category_id) REFERENCES catalog.categories(id) ON UPDATE CASCADE ON DELETE RESTRICT;


--
-- Name: products products_shop_id_fkey; Type: FK CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.products
    ADD CONSTRAINT products_shop_id_fkey FOREIGN KEY (shop_id) REFERENCES catalog.shops(id) ON UPDATE CASCADE ON DELETE RESTRICT;


--
-- Name: shops shops_owner_id_fkey; Type: FK CONSTRAINT; Schema: catalog; Owner: root
--

ALTER TABLE ONLY catalog.shops
    ADD CONSTRAINT shops_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES iam.users(id) ON UPDATE CASCADE ON DELETE RESTRICT;


--
-- Name: role_permissions role_permissions_permission_id_fkey; Type: FK CONSTRAINT; Schema: iam; Owner: root
--

ALTER TABLE ONLY iam.role_permissions
    ADD CONSTRAINT role_permissions_permission_id_fkey FOREIGN KEY (permission_id) REFERENCES iam.permissions(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: seller_applications seller_applications_user_id_fkey; Type: FK CONSTRAINT; Schema: iam; Owner: root
--

ALTER TABLE ONLY iam.seller_applications
    ADD CONSTRAINT seller_applications_user_id_fkey FOREIGN KEY (user_id) REFERENCES iam.users(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: coupons coupons_campaign_id_fkey; Type: FK CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.coupons
    ADD CONSTRAINT coupons_campaign_id_fkey FOREIGN KEY (campaign_id) REFERENCES marketing.campaigns(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: coupons coupons_shop_id_fkey; Type: FK CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.coupons
    ADD CONSTRAINT coupons_shop_id_fkey FOREIGN KEY (shop_id) REFERENCES catalog.shops(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: flash_sale_campaigns flash_sale_campaigns_created_by_fkey; Type: FK CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.flash_sale_campaigns
    ADD CONSTRAINT flash_sale_campaigns_created_by_fkey FOREIGN KEY (created_by) REFERENCES iam.users(id) ON UPDATE CASCADE ON DELETE SET NULL;


--
-- Name: flash_sale_items flash_sale_items_campaign_id_fkey; Type: FK CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.flash_sale_items
    ADD CONSTRAINT flash_sale_items_campaign_id_fkey FOREIGN KEY (campaign_id) REFERENCES marketing.flash_sale_campaigns(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: flash_sale_items flash_sale_items_sku_id_fkey; Type: FK CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.flash_sale_items
    ADD CONSTRAINT flash_sale_items_sku_id_fkey FOREIGN KEY (sku_id) REFERENCES catalog.product_skus(id) ON UPDATE CASCADE ON DELETE RESTRICT;


--
-- Name: voucher_wallets voucher_wallets_coupon_id_fkey; Type: FK CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.voucher_wallets
    ADD CONSTRAINT voucher_wallets_coupon_id_fkey FOREIGN KEY (coupon_id) REFERENCES marketing.coupons(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: voucher_wallets voucher_wallets_user_id_fkey; Type: FK CONSTRAINT; Schema: marketing; Owner: root
--

ALTER TABLE ONLY marketing.voucher_wallets
    ADD CONSTRAINT voucher_wallets_user_id_fkey FOREIGN KEY (user_id) REFERENCES iam.users(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: file_references file_references_file_id_fkey; Type: FK CONSTRAINT; Schema: platform; Owner: root
--

ALTER TABLE ONLY platform.file_references
    ADD CONSTRAINT file_references_file_id_fkey FOREIGN KEY (file_id) REFERENCES platform.file_objects(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: cart_items cart_items_cart_id_fkey; Type: FK CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.cart_items
    ADD CONSTRAINT cart_items_cart_id_fkey FOREIGN KEY (cart_id) REFERENCES trading.carts(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: carts carts_user_id_fkey; Type: FK CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.carts
    ADD CONSTRAINT carts_user_id_fkey FOREIGN KEY (user_id) REFERENCES iam.users(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: order_items order_items_order_id_fkey; Type: FK CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.order_items
    ADD CONSTRAINT order_items_order_id_fkey FOREIGN KEY (order_id) REFERENCES trading.orders(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: order_status_histories order_status_histories_order_id_fkey; Type: FK CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.order_status_histories
    ADD CONSTRAINT order_status_histories_order_id_fkey FOREIGN KEY (order_id) REFERENCES trading.orders(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: orders orders_shop_id_fkey; Type: FK CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.orders
    ADD CONSTRAINT orders_shop_id_fkey FOREIGN KEY (shop_id) REFERENCES catalog.shops(id) ON UPDATE CASCADE ON DELETE RESTRICT;


--
-- Name: orders orders_user_id_fkey; Type: FK CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.orders
    ADD CONSTRAINT orders_user_id_fkey FOREIGN KEY (user_id) REFERENCES iam.users(id) ON UPDATE CASCADE ON DELETE SET NULL;


--
-- Name: payment_transactions payment_transactions_payment_id_fkey; Type: FK CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.payment_transactions
    ADD CONSTRAINT payment_transactions_payment_id_fkey FOREIGN KEY (payment_id) REFERENCES trading.payments(id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: payments payments_user_id_fkey; Type: FK CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.payments
    ADD CONSTRAINT payments_user_id_fkey FOREIGN KEY (user_id) REFERENCES iam.users(id) ON UPDATE CASCADE ON DELETE SET NULL;


--
-- Name: refund_requests refund_requests_order_id_fkey; Type: FK CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.refund_requests
    ADD CONSTRAINT refund_requests_order_id_fkey FOREIGN KEY (order_id) REFERENCES trading.orders(id) ON UPDATE CASCADE ON DELETE RESTRICT;


--
-- Name: refund_requests refund_requests_user_id_fkey; Type: FK CONSTRAINT; Schema: trading; Owner: root
--

ALTER TABLE ONLY trading.refund_requests
    ADD CONSTRAINT refund_requests_user_id_fkey FOREIGN KEY (user_id) REFERENCES iam.users(id) ON UPDATE CASCADE ON DELETE RESTRICT;


--
-- PostgreSQL database dump complete
--


