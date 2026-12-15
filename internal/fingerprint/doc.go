// Package fingerprint computes the two hashes a receipt rests on.
//
// Exact is the SHA-256 of every byte (match level 1, "identical bytes").
//
// Content is the SHA-256 of the media payload only (match level 2, "same
// picture or video, metadata rewritten"). Importers and "fixer" tools write
// the Google Takeout JSON dates into EXIF, add XMP or change the rotation
// tag, which changes every byte hash; Content still matches after such a
// rewrite, while any change to the picture or video data itself does not.
//
// Two files match at level 2 only if their picture or video data is
// identical. A false match is the most dangerous error this package can
// make: people delete their Google library after a clean receipt. A false
// non-match only drops a file to the weaker level 3 (name, size, time). So
// the rules below are deliberately one-sided: bytes whose role is unclear are
// hashed, unknown structures are hashed, and anything that cannot be parsed
// exactly makes Content return ok=false rather than guess.
//
// # Common rules
//
// The hash starts with "takeout-receipt/content/v2/<kind>" and a NUL, so
// sums of different formats never collide and a rule change bumps the
// version (Version). v2 changed: a square-pixel PNG pHYs is metadata; a still WebP hashes its
// canvas size; every HEIF image item must have data, extents are capped and
// idat bytes cannot be reused; MP4 track boxes must nest legally and a movie
// needs some sample data; and a Motion Photo JPEG also reports a still sum. Every hashed element (segment, chunk, box, item, trailer) is
// framed with its label and length, so bytes cannot slide from one field to
// the next. Input is streamed: memory does not grow with the size of the
// image or video data. Tables that grow with the number of video samples, the
// HEIF meta box and small header boxes are held in memory with fixed caps;
// input over a cap gives ok=false.
//
// ok=false (with an empty sum) means the input is not a supported format, is
// truncated, or is malformed, including a structure that appears twice where
// a decoder expects it once (decoders disagree on which copy wins, so two
// different pictures could otherwise share a sum). err is set only when the
// reader fails with an error other than end of input.
//
// The trailer is everything after a format's own end (JPEG EOI, PNG IEND,
// GIF terminator, end of the WebP RIFF). It is hashed verbatim, unless the
// whole trailer is one repeated padding byte (all 0x00 or all 0xFF), which is
// ignored. This decides Google Motion Photos and Samsung motion pictures: a
// JPEG with an MP4 (and possibly MPF secondary images or a gain map)
// appended. Content covers the primary picture's payload plus the whole
// trailer, so a metadata rewrite of the photo still matches, while a copy
// whose embedded video was stripped or cut short does not match at level 2.
// The trailer is not parsed: metadata inside the embedded video is hashed.
//
// Sums also returns a still sum for a JPEG whose trailer holds a video (an
// "ftyp" box anywhere in it): the sum the same file would have with no
// trailer. It lets the matcher find a Motion Photo whose video a tool
// stripped, and report that video as missing, rather than match it fully.
// Content itself never uses the still sum.
//
// # JPEG ("jpeg")
//
// Hashed: every marker segment from SOI to EOI except the ones listed below,
// as marker, length and body (DQT, DHT, SOFn, DRI, DAC, DNL, SOS headers,
// reserved and unknown markers); the entropy-coded data after each SOS
// verbatim, including stuffed 0xFF00 bytes and RSTn markers (so every scan of
// a progressive JPEG), each scan into its own hash whose digest is written
// framed; and these APPn segments, which change how the picture
// looks: APP2 ICC_PROFILE (colour), APP14 Adobe (its transform flag selects
// the CMYK/YCCK decoding) and APP11 unless it holds JUMBF boxes (APP11 can
// carry JPEG XT residual image data). Then the trailer.
//
// Not hashed: all other APP0-APP15 segments (JFIF, EXIF including its
// embedded thumbnail and the Orientation tag, XMP and extended XMP, MPF,
// Photoshop IRB, maker data, JUMBF/C2PA), COM segments, and 0xFF fill bytes
// before a marker. Fill bytes before a stuffed 0x00 or an RSTn, or anything
// but a marker between segments, give ok=false. Rotating a JPEG by its EXIF Orientation tag is therefore a
// metadata change. MPF offsets point past EOI and are kept valid by tools
// when APP1 grows, and the secondary images themselves are in the trailer.
//
// # PNG ("png")
//
// Hashed: every chunk (type, length, data) except tEXt, iTXt, zTXt, eXIf,
// tIME and a pHYs with square pixels (equal X and Y density: export tools
// rewrite it and it changes no pixel; unequal densities set the pixel aspect
// ratio and are hashed), so IHDR, PLTE, tRNS, gAMA, cHRM, sRGB, iCCP, sBIT, the APNG
// chunks acTL, fcTL and fdAT, and any unknown chunk are payload. The data of
// the IDAT chunks is hashed as one stream into its own hash, whose digest is
// written framed, so splitting it into IDAT chunks differently does not
// change Content and IDAT data cannot imitate a later chunk. Then the trailer
// after IEND. Every chunk's CRC is checked; IHDR must come first and once;
// IDAT chunks must be present and consecutive (any chunk between two IDATs,
// metadata included, gives ok=false).
//
// # GIF ("gif")
//
// Hashed: the logical screen descriptor, global and local colour tables,
// image descriptors, LZW data, graphic control, plain text and application
// extensions (NETSCAPE2.0 looping), then the trailer. Not hashed: the
// "87a"/"89a" version, comment extensions and the "XMP DataXMP" application
// extension.
//
// # WebP ("webp")
//
// Hashed: every chunk in the RIFF container (fourcc, length, data) except
// EXIF and "XMP " — so VP8, VP8L, ALPH, ICCP, ANIM, ANMF and unknown chunks —
// then the trailer. VP8X is hashed only in an animation, with its EXIF and
// XMP flag bits masked: writing EXIF or XMP to a simple VP8/VP8L file makes
// tools add a VP8X chunk, and for a still picture its contents are either
// repeated by the bitstream and the ALPH/ICCP chunks or announce metadata.
// The RIFF size field and pad bytes are not hashed. An ICCP or ALPH chunk
// whose VP8X flag is clear (or with no VP8X) gives ok=false, since viewers
// ignore it. A still picture also hashes its canvas size: the VP8X canvas
// when there is one, else the size in the VP8 or VP8L bitstream header, so
// two files whose bitstreams agree but whose canvas differs do not match
// (ok=false when neither size can be read). The bitstream is not decoded.
//
// # MP4 and QuickTime ("mp4", "mov")
//
// kind is "mov" for major brand "qt  " or a file without ftyp, else "mp4".
// Content combines three separately computed hashes, so moving moov in front
// of mdat (or behind it) does not change Content:
//
//   - every top-level mdat body verbatim, in file order (the coded samples of
//     every track, including timed-metadata tracks);
//   - a description of moov: every box verbatim except udta, meta, XMP uuid,
//     free, skip and wide (skipped), with mvhd, tkhd and mdhd creation and
//     modification times zeroed, the mvhd/tkhd matrix zeroed when it is a
//     pure 0/90/180/270 degree rotation, translation included (any other
//     matrix is hashed), stco/co64 left out here, and the end of every
//     container marked, so moving a box between containers changes Content;
//   - every chunk's position as (index of the mdat body holding it, offset
//     inside that body). Absolute offsets shift by a constant when a tool
//     grows moov in front of mdat; positions inside mdat do not, and stco and
//     co64 tables give the same positions.
//
// Each chunk's extent is computed from stsc and stsz and must lie wholly
// inside one mdat body, so sample data outside mdat or past the end of a
// truncated file cannot go unhashed. ok=false for fragmented movies (moof,
// mvex), compressed movies (cmov), data references to other files, stz2,
// a second moov, duplicated sample tables, an stsc whose first-chunk numbers
// do not strictly ascend or with an empty run, header versions above 1, a
// track box outside its parent (mdia and edts in trak, minf in mdia, stbl and
// dinf in minf, which also bounds nesting), a movie whose tables locate no
// sample data at all, or more than 4096 tracks or mdat boxes. Top-level boxes other than
// ftyp, moov, mdat, free, skip, wide, udta, meta, pnot and XMP uuid are
// hashed with the moov description.
//
// # HEIC and AVIF ("heic", "avif")
//
// The meta box must come before the mdat that holds item data (the layout
// phones and tools write); otherwise ok=false. Image items are all items
// except Exif, XMP (mime application/rdf+xml) and URI items — so grid tiles,
// thumbnails, depth and auxiliary images and gain maps are image items. For
// each image item, in item-ID order: its type, hidden flag, protection
// index, each associated
// property (essential bit and the whole property box: hvcC/av1C, ispe, colr,
// irot, imir, clap, pixi, ...) and its coded data (the item's extents,
// concatenated, from mdat or idat). Then the primary item and every item
// reference (dimg tile order, thmb, auxl, ...) except those from metadata
// items, with item IDs replaced by ordinals among image items. Then every
// meta or iprp child the parser does not interpret (grpl entity groups, ipro,
// ...) verbatim. Then every
// other top-level box verbatim except ftyp, free and skip — for example a
// motion-photo video box. So a tool that rewrites Exif or adds XMP (new items
// and references, relocated data, shifted offsets) still matches.
// Orientation in HEIF is the irot/imir property and is hashed, unlike the
// JPEG Orientation tag: metadata tools do not rewrite it, and hashing it can
// only cause a false non-match.
//
// ok=false for image sequences (msf1, hevc, avis brands), a moov box, iloc
// construction method 2, data references, "to end of file" extents,
// overlapping extents, extents outside an mdat body, idat bytes referenced
// more often than idat holds them, more than 16384 extents, an image item
// with no iloc entry or no data, duplicated meta structures or a primary item
// that is not an image item.
//
// # Dependencies
//
// Standard library only.
package fingerprint
