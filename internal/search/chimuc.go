// internal/search/chimuc.go
//
// Index products_v<phiên bản> đứng sau alias products: tên và cấu hình của
// search/infrastructure/product-index.config.ts (SP6 lát 1).
package search

import (
	"strings"
	"time"
)

// tienToIndex: SEARCH_INDEX_PREFIX (search/constants/search-events.ts).
const tienToIndex = "products_v"

// cauHinhIndexProducts là JSON.stringify({settings, mappings}) của Nest ngoài
// production, từng byte (testdata/chi-muc-products-nest.json).
const cauHinhIndexProducts = `{"settings":{"number_of_shards":1,"number_of_replicas":0,"analysis":{` +
	`"analyzer":{` +
	`"vi_analyzer":{"type":"custom","tokenizer":"icu_tokenizer","filter":["lowercase","icu_folding"]},` +
	`"vi_search_analyzer":{"type":"custom","tokenizer":"icu_tokenizer","filter":["lowercase","icu_folding"]},` +
	`"edge_ngram_analyzer":{"type":"custom","tokenizer":"edge_ngram_tokenizer","filter":["lowercase","icu_folding"]}},` +
	`"tokenizer":{"edge_ngram_tokenizer":{"type":"edge_ngram","min_gram":2,"max_gram":20,"token_chars":["letter","digit"]}}}},` +
	`"mappings":{"dynamic":"strict","properties":{` +
	`"productId":{"type":"keyword"},"shopId":{"type":"keyword"},"categoryId":{"type":"keyword"},"categoryPath":{"type":"keyword"},` +
	`"name":{"type":"text","analyzer":"vi_analyzer","search_analyzer":"vi_search_analyzer","fields":{` +
	`"autocomplete":{"type":"text","analyzer":"edge_ngram_analyzer"},"raw":{"type":"keyword"}}},` +
	`"description":{"type":"text","analyzer":"vi_analyzer"},` +
	`"minPrice":{"type":"long"},"maxPrice":{"type":"long"},"avgRating":{"type":"float"},` +
	`"reviewCount":{"type":"integer"},"soldCount":{"type":"integer"},"status":{"type":"keyword"},` +
	`"isFlashSale":{"type":"boolean"},"isDeleted":{"type":"boolean"},` +
	`"thumbnailUrl":{"type":"keyword","index":false},"slug":{"type":"keyword"},` +
	`"skuAttributes":{"type":"nested","properties":{"key":{"type":"keyword"},"value":{"type":"keyword"}}},` +
	`"createdAt":{"type":"date"},"updatedAt":{"type":"date"}}}}`

// CauHinhIndexProducts là thân của lệnh tạo index. production có một bản sao.
func CauHinhIndexProducts(env string) []byte {
	if env == "production" {
		return []byte(strings.Replace(cauHinhIndexProducts, `"number_of_replicas":0`, `"number_of_replicas":1`, 1))
	}
	return []byte(cauHinhIndexProducts)
}

// TenIndexProducts = buildIndexName(version).
func TenIndexProducts(phienBan string) string { return tienToIndex + phienBan }

// PhienBanIndex = generateIndexVersion(): 1_YYYYMMDDHHmm theo UTC. Hai lần
// trong cùng một phút trùng tên.
func PhienBanIndex(luc time.Time) string { return "1_" + luc.UTC().Format("200601021504") }
