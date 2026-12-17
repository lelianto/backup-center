// Synthetic fixture for the fresh source database created by mongo.sh.

const records = [
  {
    _id: 1,
    label: "first-fixture",
    active: true,
    amount: NumberDecimal("12.50"),
    createdAt: new Date("2026-01-02T03:04:05.123Z"),
    payload: {kind: "alpha", items: [1, 2, 3]},
    raw: BinData(0, "AP8Q"),
    note: null
  },
  {
    _id: 2,
    label: "second-fixture",
    active: false,
    amount: NumberInt(7),
    createdAt: new Date("2026-02-03T04:05:06.000Z"),
    payload: {kind: "beta", nested: {flag: true}},
    raw: BinData(0, "2w=="),
    note: "catatan"
  },
  {
    _id: 3,
    label: "unicode-fixture-éñ",
    active: true,
    amount: 99.99,
    createdAt: new Date("2026-03-04T05:06:07.000Z"),
    payload: {kind: "gamma", text: "a\"b"},
    raw: BinData(0, "3q2+7w=="),
    note: ""
  }
];

const result = db.records.insertMany(records);
if (!result.acknowledged) {
  quit(1);
}
