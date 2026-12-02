package pricing

// fixtureDimension is one on-demand price tier baked into a bulk-catalog
// test fixture (see bulk_fixtures_test.go's bulkFixtureProduct), letting a
// test build the shape a real AWS bulk file has without any network call.
type fixtureDimension struct {
	unit       string
	beginRange string
	endRange   string
	usd        string
}
