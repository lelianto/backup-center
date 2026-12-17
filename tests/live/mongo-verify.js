// Prints a deterministic snapshot of the records collection in the URI
// database. Run against the source and the restored target, then compare.
const docs = db.records.find().sort({_id: 1}).toArray();
print(EJSON.stringify(docs, {relaxed: false}));
print("count=" + db.records.countDocuments({}));
