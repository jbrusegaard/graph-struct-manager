// Binds the traversal source gAnyID to the graph graphAnyID (see
// tinkergraph-any-id.properties). The script scripts/empty-sample.groovy
// binds g to the default graph.
def globals = [:]

globals << [gAnyID : traversal().withEmbedded(graphAnyID)]
