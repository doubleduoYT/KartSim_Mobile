package mobile.kartsim.game;

record ByteRange(long start, long end) {
    long length() {
        return end - start + 1;
    }

    static ByteRange parse(String header, long size) {
        if (size <= 0 || !header.startsWith("bytes=")) return null;
        String value = header.substring(6);
        int dash = value.indexOf('-');
        if (dash < 0 || value.indexOf('-', dash + 1) >= 0) return null;
        String left = value.substring(0, dash);
        String right = value.substring(dash + 1);
        if (!left.matches("[0-9]*") || !right.matches("[0-9]*")) return null;
        try {
            if (left.isEmpty()) {
                long suffix = Long.parseLong(right);
                return suffix == 0 ? null : new ByteRange(Math.max(0, size - suffix), size - 1);
            }
            long start = Long.parseLong(left);
            long end = right.isEmpty() ? size - 1 : Math.min(Long.parseLong(right), size - 1);
            return end < start ? null : new ByteRange(start, end);
        } catch (NumberFormatException invalid) {
            return null;
        }
    }
}
