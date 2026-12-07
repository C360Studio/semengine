// Package geojson provides Go types and JSON I/O for RFC 7946 GeoJSON,
// the geometry exchange format of modern geospatial APIs.
//
// # What it ships
//
// Every RFC 7946 geometry kind as a Go struct, the shared [Geometry]
// interface, the [Position] coordinate primitive, the [Feature] and
// [FeatureCollection] containers, and a decoder ([UnmarshalGeometry])
// that picks the concrete kind from the "type" member RFC 7946
// requires. [Position.Normalize] and each geometry's Normalize wrap
// longitudes and clamp latitudes into the WGS84 range. [ComputeBBox]
// computes a 2D bounding box, and [Polygon.Contains] tests whether a
// point lies inside a polygon.
//
// # Scope
//
//   - Point-in-polygon is the only spatial test. Buffer, union,
//     intersection and other spatial algebra belong in a library built
//     for them.
//   - WGS84 is the only coordinate reference system; RFC 7946 removed
//     the others.
//   - JSON only; no XML or GML.
//
// # Coordinate order
//
// RFC 7946 orders coordinates [longitude, latitude], the opposite of
// the "lat,lon" pair many geocoders and older formats use. [NewPosition]
// takes longitude first and [Position.Lon] and [Position.Lat] name each
// coordinate, so the order is explicit at every call site.
//
// # Limits
//
// [UnmarshalGeometry] refuses a GeometryCollection nested more than
// eight deep. Containment and bounding boxes are planar: a polygon that
// crosses the antimeridian must be split at ±180 by the caller.
//
// Specification: https://datatracker.ietf.org/doc/html/rfc7946
package geojson
