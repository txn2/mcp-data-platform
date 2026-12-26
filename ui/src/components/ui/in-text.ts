/** For something to press inside a sentence. On a phone its touch area is 44px high, and an equal negative
 * margin keeps the line as high as the others. Its neighbours above and below must be text, not links. */
export const IN_TEXT = "max-md:-my-3.5 max-md:min-w-11 max-md:py-3.5";

/** For a date or a number inside a sentence that shows more when it is touched. Its touch area stays 44px high
 * around it, and the line stays as high as the others. */
export const IN_LINE = "max-md:min-h-0";
