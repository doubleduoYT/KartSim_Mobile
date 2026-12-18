package mobile.kartsim.game;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertNull;
import org.junit.Test;

public class ByteRangeTest {
    @Test public void resolvesClosedOpenEndedAndSuffixRanges() {
        assertEquals(new ByteRange(2, 5), ByteRange.parse("bytes=2-5", 10));
        assertEquals(new ByteRange(8, 9), ByteRange.parse("bytes=8-", 10));
        assertEquals(new ByteRange(7, 9), ByteRange.parse("bytes=-3", 10));
        assertEquals(new ByteRange(9, 9), ByteRange.parse("bytes=9-100", 10));
        assertEquals(new ByteRange(0, 9), ByteRange.parse("bytes=-100", 10));
    }

    @Test public void rejectsUnsatisfiableAndUnsupportedRanges() {
        for (String header : new String[] {"bytes=10-", "bytes=6-5", "bytes=-0",
                "bytes=1-2,4-5", "bytes=+1-2", "bytes=999999999999999999999-", "items=0-2"}) {
            assertNull(header, ByteRange.parse(header, 10));
        }
        assertNull(ByteRange.parse("bytes=0-", 0));
    }
}
